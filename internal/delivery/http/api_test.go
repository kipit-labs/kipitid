package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/infrastructure/federation"
	"github.com/kipit-labs/kipitid/internal/infrastructure/security"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

const pw = "correct horse"

// mails records what the API sends instead of reaching a mail server; failing makes it fail.
type mails struct {
	mu      sync.Mutex // background sends may overlap
	sent    []string
	failing bool
}

func (m *mails) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failing {
		return errors.New("smtp down")
	}
	m.sent = append(m.sent, to+"\n"+subject+"\n"+body)
	return nil
}

// newAPI serves the API on a fresh SQLite database; m is nil for email off.
func newAPI(t *testing.T, cfg config.Config, m *mails) *API {
	t.Helper()
	st, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "kipitid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg.SetupToken, cfg.AppURL = "setup", "http://example.com"
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var mailer domain.Mailer
	if m != nil {
		mailer = m
	}
	pk, err := webauthn.New(cfg.AppURL)
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := age.New(age.NewIdentity())
	if err != nil {
		t.Fatal(err)
	}
	svc := auth.NewService(st, security.NewBcryptHasher(4), mailer,
		auth.Options{SetupToken: cfg.SetupToken, AppURL: cfg.AppURL, Registration: cfg.RegistrationEnabled, PasswordsOff: cfg.PasswordsOff, Passkeys: pk, Secrets: secrets, Federation: federation.New(nil)}, log)
	if err := svc.InitAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	return New(svc, cfg, log)
}

type req struct {
	method, path, body, cookie string
	header                     map[string]string
	// remote is the client's address, httptest's 192.0.2.1:1234 when empty.
	remote string
}

// do sends a request as from http://example.com (httptest's host), JSON when it has a body.
func do(a *API, r req) *httptest.ResponseRecorder {
	hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	if r.body != "" {
		hr.Header.Set("Content-Type", "application/json")
	}
	for k, v := range r.header {
		hr.Header.Set(k, v)
	}
	if r.remote != "" {
		hr.RemoteAddr = r.remote
	}
	if r.cookie != "" {
		hr.AddCookie(&http.Cookie{Name: a.cookieName(sessionCookie), Value: r.cookie})
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, hr)
	return w
}

func code(w *httptest.ResponseRecorder) string {
	var e apiError
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Code
}

func want(t *testing.T, what string, w *httptest.ResponseRecorder, status int, c string) {
	t.Helper()
	if w.Code != status || code(w) != c {
		t.Fatalf("%s: %d %s, want %d %q", what, w.Code, w.Body, status, c)
	}
}

func sessionOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if strings.TrimPrefix(c.Name, "__Host-") == sessionCookie {
			return c
		}
	}
	t.Fatalf("no session cookie: %d %s", w.Code, w.Body)
	return nil
}

// setUp creates the admin and returns their session token.
func setUp(t *testing.T, a *API) string {
	t.Helper()
	w := do(a, req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","name":"Admin","password":"` + pw + `"}`})
	if w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	return sessionOf(t, w).Value
}

func TestSameOrigin(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	login := `{"email":"a@b.c","password":"whatever12"}`
	for name, h := range map[string]map[string]string{
		"another origin":      {"Origin": "https://evil.example"},
		"a sibling subdomain": {"Origin": "https://trek.example.com", "Sec-Fetch-Site": "same-site"},
		"cross-site fetch":    {"Sec-Fetch-Site": "cross-site"},
		"an opaque origin":    {"Origin": "null"},
	} {
		want(t, name, do(a, req{method: "POST", path: "/api/auth/login", body: login, header: h}), http.StatusForbidden, "cross_origin")
	}
	for name, h := range map[string]map[string]string{
		"same origin":       {"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"},
		"a non-browser one": nil,
	} {
		if w := do(a, req{method: "POST", path: "/api/auth/login", body: login, header: h}); w.Code == http.StatusForbidden {
			t.Errorf("%s refused: %s", name, w.Body)
		}
	}
	if w := do(a, req{method: "GET", path: "/api/health", header: map[string]string{"Origin": "https://evil.example"}}); w.Code != http.StatusNoContent {
		t.Errorf("cross-origin GET: %d", w.Code)
	}
}

// Only JSON bodies are read: an HTML form, which a cross-site page can post without preflight, is refused.
func TestJSONOnly(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"a@b.c","password":"x"}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	want(t, "text/plain", w, http.StatusBadRequest, "invalid_body")
	want(t, "unknown field", do(a, req{method: "POST", path: "/api/auth/login", body: `{"bogus":1}`}), http.StatusBadRequest, "invalid_body")
}

func TestSessionCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		a := newAPI(t, config.Config{CookieSecure: secure}, nil)
		w := do(a, req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","password":"` + pw + `"}`})
		c := sessionOf(t, w)
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != secure || c.Path != "/" || c.Domain != "" || c.MaxAge != int(auth.SessionTTL.Seconds()) {
			t.Errorf("secure %v: cookie = %+v", secure, c)
		}
		// Over HTTPS the browser keeps a __Host- cookie to this host alone: a sibling subdomain can't plant one.
		for _, c := range w.Result().Cookies() {
			if secure != strings.HasPrefix(c.Name, "__Host-") {
				t.Errorf("secure %v: cookie name %s", secure, c.Name)
			}
		}
		if secure {
			planted := do(a, req{method: "GET", path: "/api/me", header: map[string]string{"Cookie": sessionCookie + "=" + c.Value}})
			want(t, "unprefixed cookie over HTTPS", planted, http.StatusUnauthorized, "signed_out")
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("API answer cacheable: %v", w.Header())
		}
		w = do(a, req{method: "POST", path: "/api/auth/logout", cookie: c.Value})
		if c := sessionOf(t, w); c.MaxAge >= 0 || c.Value != "" {
			t.Errorf("logout cookie = %+v", c)
		}
	}
}

func TestSignedOut(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	for _, route := range []string{"GET /api/me", "GET /api/admin/users", "GET /api/nope"} {
		method, path, _ := strings.Cut(route, " ")
		want(t, route, do(a, req{method: method, path: path}), http.StatusUnauthorized, "signed_out")
	}
	want(t, "forged session", do(a, req{method: "GET", path: "/api/me", cookie: "forged"}), http.StatusUnauthorized, "signed_out")
	admin := setUp(t, a)
	w := do(a, req{method: "GET", path: "/api/me", cookie: admin})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"groups":["admin"]`) || strings.Contains(w.Body.String(), "hash") {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	want(t, "unknown endpoint", do(a, req{method: "GET", path: "/api/nope", cookie: admin}), http.StatusNotFound, "not_found")
}

// Errors keep their kind's status and their code, with the params the UI fills its message with.
func TestErrorStatuses(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	for i := range 5 {
		w := do(a, req{method: "POST", path: "/api/auth/login", body: `{"email":"x@b.c","password":"wrong password"}`})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	want(t, "locked", do(a, req{method: "POST", path: "/api/auth/login", body: `{"email":"x@b.c","password":"wrong password"}`}),
		http.StatusTooManyRequests, "account_locked")
	w := do(a, req{method: "PATCH", path: "/api/me", body: `{"name":"` + strings.Repeat("a", 81) + `"}`, cookie: admin})
	want(t, "long name", w, http.StatusBadRequest, "name_too_long")
	if !strings.Contains(w.Body.String(), `"params":{"max":80}`) {
		t.Errorf("params missing: %s", w.Body)
	}
	for _, c := range []struct{ name, code string }{{"a", "invalid_username"}, {"Root", "username_reserved"}} {
		want(t, c.name, do(a, req{method: "PUT", path: "/api/me/username", body: `{"username":"` + c.name + `"}`, cookie: admin}),
			http.StatusBadRequest, c.code)
	}
	if w := do(a, req{method: "PUT", path: "/api/me/username", body: `{"username":"Ada"}`, cookie: admin}); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"username":"ada"`) {
		t.Errorf("set: %d %s", w.Code, w.Body)
	}
	want(t, "unknown user", do(a, req{method: "PUT", path: "/api/admin/users/nope/ban", body: `{"reason":"x"}`, cookie: admin}), http.StatusNotFound, "not_found")
	want(t, "own groups", do(a, req{method: "DELETE", path: "/api/admin/users/x/groups/nope", cookie: admin}), http.StatusBadRequest, "unknown_group")
}

func TestFail(t *testing.T) {
	var buf bytes.Buffer
	a := &API{log: slog.New(slog.NewTextHandler(&buf, nil))}
	for err, status := range map[error]int{
		fmt.Errorf("x: %w", domain.ErrInvalid):  http.StatusBadRequest,
		fmt.Errorf("x: %w", domain.ErrConflict): http.StatusConflict,
		context.Canceled:                        499,
		errors.New("disk full"):                 http.StatusInternalServerError,
	} {
		w := httptest.NewRecorder()
		a.fail(w, err)
		if w.Code != status {
			t.Errorf("%v: %d, want %d", err, w.Code, status)
		}
	}
	if strings.Count(buf.String(), "level=ERROR") != 1 {
		t.Errorf("only the real failure is logged as an error: %s", buf.String())
	}
}

func TestLoginLimiter(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	var w *httptest.ResponseRecorder
	for i := range 11 {
		// A new email each time: the account lock stays out of it.
		w = do(a, req{method: "POST", path: "/api/auth/login", body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
	}
	want(t, "11th failed sign-in", w, http.StatusTooManyRequests, "too_many_attempts")
}

// A success leaves the IP's failures counted: an attacker with an account of their own would otherwise reset the
// limiter at will and guess forever.
func TestLoginLimiterSurvivesSuccess(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	setUp(t, a)
	fail := func(i int) *httptest.ResponseRecorder {
		return do(a, req{method: "POST", path: "/api/auth/login", body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
	}
	for i := range 9 {
		want(t, fmt.Sprint("failure ", i), fail(i), http.StatusUnauthorized, "invalid_credentials")
	}
	ok := `{"email":"admin@b.c","password":"` + pw + `"}`
	if w := do(a, req{method: "POST", path: "/api/auth/login", body: ok}); w.Code != http.StatusOK {
		t.Fatalf("own account: %d %s", w.Code, w.Body)
	}
	want(t, "10th failure", fail(9), http.StatusUnauthorized, "invalid_credentials")
	want(t, "after 10 failures, even the right password", do(a, req{method: "POST", path: "/api/auth/login", body: ok}),
		http.StatusTooManyRequests, "too_many_attempts")
}

// Sign-in gives the browser a device cookie, which lets it through the lock that failures from many networks put on
// an email: the owner isn't locked out of their own browser.
func TestDeviceCookie(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	w := do(a, req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","password":"` + pw + `"}`})
	var device *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == deviceCookie {
			device = c
		}
	}
	if device == nil || !device.HttpOnly || device.SameSite != http.SameSiteLaxMode || device.MaxAge != int(auth.DeviceTTL.Seconds()) {
		t.Fatalf("device cookie = %+v", device)
	}
	for i := range 20 {
		w := do(a, req{method: "POST", path: "/api/auth/login", remote: fmt.Sprintf("203.0.113.%d:1234", i+1),
			body: `{"email":"admin@b.c","password":"wrong password"}`})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	ok := `{"email":"admin@b.c","password":"` + pw + `"}`
	want(t, "another browser", do(a, req{method: "POST", path: "/api/auth/login", body: ok}), http.StatusTooManyRequests, "account_locked")
	if w := do(a, req{method: "POST", path: "/api/auth/login", body: ok, header: map[string]string{"Cookie": device.Name + "=" + device.Value}}); w.Code != http.StatusOK {
		t.Errorf("known device: %d %s", w.Code, w.Body)
	}
}

// An IPv6 subscriber holds a whole /64: its addresses share one count.
func TestLoginLimiterIPv6Network(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	for i := range 10 {
		w := do(a, req{method: "POST", path: "/api/auth/login", remote: fmt.Sprintf("[2001:db8:1:2::%x]:1234", i+1),
			body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	want(t, "same /64", do(a, req{method: "POST", path: "/api/auth/login", remote: "[2001:db8:1:2:ffff::1]:1234",
		body: `{"email":"z@b.c","password":"wrong password"}`}), http.StatusTooManyRequests, "too_many_attempts")
	want(t, "another /64", do(a, req{method: "POST", path: "/api/auth/login", remote: "[2001:db8:1:3::1]:1234",
		body: `{"email":"z@b.c","password":"wrong password"}`}), http.StatusUnauthorized, "invalid_credentials")
}

// Asking for reset emails is limited per IP whether or not the email has an account.
func TestForgotLimiter(t *testing.T) {
	m := &mails{}
	a := newAPI(t, config.Config{}, m)
	setUp(t, a)
	for i := range 5 {
		w := do(a, req{method: "POST", path: "/api/auth/password/forgot", body: fmt.Sprintf(`{"email":"a%d@b.c"}`, i)})
		if w.Code != http.StatusNoContent {
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body)
		}
	}
	want(t, "6th", do(a, req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"admin@b.c"}`}), http.StatusTooManyRequests, "too_many_attempts")
	if len(m.sent) != 0 {
		t.Errorf("sent %v", m.sent)
	}
	off := newAPI(t, config.Config{}, nil)
	want(t, "email off", do(off, req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"admin@b.c"}`}), http.StatusBadRequest, "email_disabled")
}

// A mail server down answers the same as an unknown email: a 500 would tell which emails have an account.
func TestForgotMailServerDown(t *testing.T) {
	a := newAPI(t, config.Config{}, &mails{failing: true})
	setUp(t, a)
	for _, email := range []string{"admin@b.c", "nobody@b.c"} {
		if w := do(a, req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"` + email + `"}`}); w.Code != http.StatusNoContent {
			t.Errorf("%s: %d %s", email, w.Code, w.Body)
		}
	}
	a.auth.Wait()
}

// TestErrorCodesTranslated checks every error code the API can answer with has a message in each web catalog, and
// every audit kind a label.
func TestErrorCodesTranslated(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		var cat struct {
			Errors map[string]string
			Audit  struct{ Kinds map[string]string }
		}
		for _, file := range []string{"errors.json", "admin.json"} {
			raw, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "app", "src", "locales", lang, file))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &cat); err != nil {
				t.Fatalf("%s/%s: %v", lang, file, err)
			}
		}
		for _, c := range append(append([]string{}, domain.Codes...), apiCodes...) {
			if cat.Errors[c] == "" {
				t.Errorf("%s/errors.json: missing errors.%s", lang, c)
			}
		}
		for _, k := range domain.AuditKinds {
			if cat.Audit.Kinds[string(k)] == "" {
				t.Errorf("%s/admin.json: missing audit.kinds.%s", lang, k)
			}
		}
	}
}

func TestSecureHeaders(t *testing.T) {
	for _, https := range []bool{false, true} {
		w := httptest.NewRecorder()
		SecureHeaders(http.NotFoundHandler(), https).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		h := w.Header()
		if h.Get("X-Frame-Options") != "DENY" || !strings.Contains(h.Get("Content-Security-Policy"), "frame-ancestors 'none'") ||
			h.Get("X-Content-Type-Options") != "nosniff" || (h.Get("Strict-Transport-Security") != "") != https {
			t.Errorf("https %v: %v", https, h)
		}
	}
}

func TestRealIP(t *testing.T) {
	cluster := []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16")}
	tests := []struct {
		name    string
		header  string
		remote  string
		headers map[string][]string
		want    string
	}{
		{"no header configured keeps the socket", "", "1.2.3.4:5", map[string][]string{"CF-Connecting-IP": {"6.6.6.6"}}, "1.2.3.4:5"},
		{"trusted proxy's header", "CF-Connecting-IP", "10.42.0.5:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "1.1.1.1"},
		{"untrusted peer cannot pick its IP", "CF-Connecting-IP", "8.8.8.8:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "8.8.8.8:1234"},
		{"invalid header keeps the socket", "CF-Connecting-IP", "10.42.0.5:1234", map[string][]string{"CF-Connecting-IP": {"nope"}}, "10.42.0.5:1234"},
		{"repeated single-value header rejected", "X-Real-IP", "10.42.0.5:1234", map[string][]string{"X-Real-IP": {"1.1.1.1", "2.2.2.2"}}, "10.42.0.5:1234"},
		{"forwarded-for takes the hop before the proxies", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"6.6.6.6, 1.1.1.1, 10.42.0.9"}}, "1.1.1.1"},
		{"forwarded-for with only proxies", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"10.42.0.8"}}, "10.42.0.5:1234"},
		{"forwarded-for with garbage", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"1.1.1.1, junk"}}, "10.42.0.5:1234"},
		{"IPv4-mapped peer is trusted", "CF-Connecting-IP", "[::ffff:10.42.0.5]:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "1.1.1.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remote
			for k, vs := range tt.headers {
				for _, v := range vs {
					r.Header.Add(k, v)
				}
			}
			var got string
			RealIP(tt.header, cluster, slog.New(slog.DiscardHandler))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.RemoteAddr
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got != tt.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tt.want)
			}
		})
	}
}

// A proxy kipitid isn't told about makes every client one IP in the limits and the log; a trusted range that covers
// the internet lets anyone pick their IP. Both are said at once in the logs.
func TestRealIPWarnings(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	h := RealIP("", nil, log)(http.NotFoundHandler())
	for range 3 {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if n := strings.Count(buf.String(), "KIPITID_REAL_IP_HEADER"); n != 1 {
		t.Errorf("%d warnings about the proxy: %s", n, buf.String())
	}
	for prefix, wide := range map[string]bool{"0.0.0.0/0": true, "::/0": true, "8.0.0.0/7": true, "10.0.0.0/8": false,
		"2001:db8::/32": false, "127.0.0.1/32": false} {
		buf.Reset()
		RealIP("X-Forwarded-For", []netip.Prefix{netip.MustParsePrefix(prefix)}, log)
		if strings.Contains(buf.String(), "level=WARN") != wide {
			t.Errorf("%s: wide %v, logged %q", prefix, wide, buf.String())
		}
	}
}
