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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/passkeys"
	"github.com/kipit-labs/kipitid/accounts/security"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/infrastructure/federation"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

const pw = "correct horse"

// kipitid's cookies (accountshttp's, named kipitid).
const (
	sessionCookie  = "kipitid_session"
	deviceCookie   = "kipitid_device"
	mfaCookie      = "kipitid_mfa"
	externalCookie = "kipitid_external"
)

// cookieName is a cookie's name as kipitid sets it: __Host- over HTTPS.
func cookieName(a *API, name string) string {
	if a.cfg.CookieSecure {
		return "__Host-" + name
	}
	return name
}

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
	pk, err := passkeys.New(cfg.AppURL, "kipitid")
	if err != nil {
		t.Fatal(err)
	}
	secrets, err := age.New(age.NewIdentity())
	if err != nil {
		t.Fatal(err)
	}
	var store domain.PictureStore
	if cfg.S3 != nil {
		store = bucket{}
	}
	svc := auth.NewService(st, security.NewBcryptHasher(4), mailer,
		auth.Options{Pictures: store, SetupToken: cfg.SetupToken, AppURL: cfg.AppURL, Registration: cfg.RegistrationEnabled, PasswordsOff: cfg.PasswordsOff, Passkeys: pk, Secrets: secrets, Federation: federation.New(nil)}, log)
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
		hr.AddCookie(&http.Cookie{Name: cookieName(a, sessionCookie), Value: r.cookie})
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
			// The accounts package names its module's own kinds.
			if !slices.Contains(accounts.AuditKinds, k) && cat.Audit.Kinds[string(k)] == "" {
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

// enroll turns TOTP on for the session's account and returns the secret and recovery codes; the session has then
// passed it.
func enroll(t *testing.T, a *API, session string) (string, []string) {
	t.Helper()
	w := do(a, req{method: "POST", path: "/api/me/totp", body: `{"password":"` + pw + `"}`, cookie: session})
	var setup auth.TOTPSetup
	if err := json.Unmarshal(w.Body.Bytes(), &setup); err != nil || w.Code != http.StatusOK {
		t.Fatalf("begin TOTP: %d %s", w.Code, w.Body)
	}
	w = do(a, req{method: "PUT", path: "/api/me/totp", body: `{"code":"` + auth.TOTPCode(setup.Secret, time.Now()) + `"}`, cookie: session})
	var codes struct{ RecoveryCodes []string }
	if err := json.Unmarshal(w.Body.Bytes(), &codes); err != nil || w.Code != http.StatusOK || len(codes.RecoveryCodes) != 10 {
		t.Fatalf("enable TOTP: %d %s", w.Code, w.Body)
	}
	return setup.Secret, codes.RecoveryCodes
}

func cookieOf(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if strings.TrimPrefix(c.Name, "__Host-") == name {
			return c
		}
	}
	return nil
}

// kipitid's own parts of the account routes: its profile in PATCH /api/me, its groups rule, its unknown routes, and
// where outside providers send the browser back.
func TestKipitidAccountRoutes(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	want(t, "unknown endpoint, signed out", do(a, req{method: "GET", path: "/api/nope"}), http.StatusUnauthorized, "signed_out")
	admin := setUp(t, a)
	enroll(t, a, admin)
	want(t, "unknown endpoint", do(a, req{method: "GET", path: "/api/nope", cookie: admin}), http.StatusNotFound, "not_found")
	w := do(a, req{method: "PATCH", path: "/api/me", body: `{"name":"` + strings.Repeat("a", 81) + `"}`, cookie: admin})
	want(t, "long name", w, http.StatusBadRequest, "name_too_long")
	if !strings.Contains(w.Body.String(), `"params":{"max":80}`) {
		t.Errorf("params missing: %s", w.Body)
	}
	want(t, "unit", do(a, req{method: "PATCH", path: "/api/me", body: `{"unit":"stone"}`, cookie: admin}), http.StatusBadRequest, "invalid_unit")
	want(t, "not JSON", do(a, req{method: "PATCH", path: "/api/me", body: `{`, cookie: admin}), http.StatusBadRequest, "invalid_body")
	if w := do(a, req{method: "PATCH", path: "/api/me", body: `{"unit":"lb","visibility":"public"}`, cookie: admin}); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"unit":"lb"`) {
		t.Errorf("profile: %d %s", w.Code, w.Body)
	}
	want(t, "own groups", do(a, req{method: "DELETE", path: "/api/admin/users/x/groups/nope", cookie: admin}), http.StatusBadRequest, "unknown_group")
	if auth.ExternalCallbackPath != accountshttp.CallbackPath {
		t.Errorf("providers send the browser back to %s, served at %s", auth.ExternalCallbackPath, accountshttp.CallbackPath)
	}
}

// kipitid's own admin routes read JSON only too, as the account routes do: a cross-site form can't post to them. A
// logo upload that breaks off is the body's fault, not the server's.
func TestOwnRoutesReadJSONOnly(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	for _, route := range []string{"PUT /api/admin/branding", "POST /api/admin/clients", "PUT /api/admin/clients/wiki",
		"POST /api/admin/clients/wiki/secret", "POST /api/admin/providers"} {
		method, path, _ := strings.Cut(route, " ")
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "text/plain")
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin})
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		want(t, route+" as text", w, http.StatusBadRequest, "invalid_body")
		want(t, route+" unknown field", do(a, req{method: method, path: path, body: `{"bogus":1}`, cookie: admin}), http.StatusBadRequest, "invalid_body")
	}
	r := httptest.NewRequest("PUT", "/api/admin/branding/logo", iotest.ErrReader(errors.New("connection reset")))
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin})
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	want(t, "a broken upload", w, http.StatusBadRequest, "invalid_body")
}
