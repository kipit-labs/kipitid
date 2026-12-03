package accountshttp_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

func TestSameOrigin(t *testing.T) {
	a := newApp(t, config{})
	login := `{"email":"a@b.c","password":"whatever12"}`
	for name, h := range map[string]map[string]string{
		"another origin":      {"Origin": "https://evil.example"},
		"a sibling subdomain": {"Origin": "https://trek.example.com", "Sec-Fetch-Site": "same-site"},
		"cross-site fetch":    {"Sec-Fetch-Site": "cross-site"},
		"an opaque origin":    {"Origin": "null"},
	} {
		want(t, name, a.do(req{method: "POST", path: "/api/auth/login", body: login, header: h}), http.StatusForbidden, "cross_origin")
	}
	for name, h := range map[string]map[string]string{
		"same origin":       {"Origin": "http://example.com", "Sec-Fetch-Site": "same-origin"},
		"a non-browser one": nil,
	} {
		if w := a.do(req{method: "POST", path: "/api/auth/login", body: login, header: h}); w.Code == http.StatusForbidden {
			t.Errorf("%s refused: %s", name, w.Body)
		}
	}
	if w := a.do(req{method: "GET", path: "/api/health", header: map[string]string{"Origin": "https://evil.example"}}); w.Code != http.StatusNoContent {
		t.Errorf("cross-origin GET: %d", w.Code)
	}
}

// Only JSON bodies are read: an HTML form, which a cross-site page can post without preflight, is refused.
func TestJSONOnly(t *testing.T) {
	a := newApp(t, config{})
	r := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"a@b.c","password":"x"}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	want(t, "text/plain", w, http.StatusBadRequest, "invalid_body")
	want(t, "unknown field", a.do(req{method: "POST", path: "/api/auth/login", body: `{"bogus":1}`}), http.StatusBadRequest, "invalid_body")
}

func TestSessionCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		a := newApp(t, config{secure: secure})
		w := a.do(req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","password":"` + pw + `"}`})
		c := sessionOf(t, w)
		if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Secure != secure || c.Path != "/" || c.Domain != "" || c.MaxAge != int(accounts.SessionTTL.Seconds()) {
			t.Errorf("secure %v: cookie = %+v", secure, c)
		}
		// Over HTTPS the browser keeps a __Host- cookie to this host alone: a sibling subdomain can't plant one.
		for _, c := range w.Result().Cookies() {
			if secure != strings.HasPrefix(c.Name, "__Host-") {
				t.Errorf("secure %v: cookie name %s", secure, c.Name)
			}
		}
		if secure {
			planted := a.do(req{method: "GET", path: "/api/me", header: map[string]string{"Cookie": "kipitfit_session=" + c.Value}})
			want(t, "unprefixed cookie over HTTPS", planted, http.StatusUnauthorized, "signed_out")
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("API answer cacheable: %v", w.Header())
		}
		w = a.do(req{method: "POST", path: "/api/auth/logout", cookie: c.Value})
		if c := sessionOf(t, w); c.MaxAge >= 0 || c.Value != "" {
			t.Errorf("logout cookie = %+v", c)
		}
	}
}

// Signed out, the account routes, the app's own and the unknown ones alike answer signed_out; signed in, the app's
// own route sees who it is.
func TestSignedOut(t *testing.T) {
	a := newApp(t, config{})
	for _, route := range []string{"GET /api/me", "GET /api/admin/users", "GET /api/nope", "GET /api/workouts", "GET /api/admin/stats"} {
		method, path, _ := strings.Cut(route, " ")
		want(t, route, a.do(req{method: method, path: path}), http.StatusUnauthorized, "signed_out")
	}
	want(t, "forged session", a.do(req{method: "GET", path: "/api/me", cookie: "forged"}), http.StatusUnauthorized, "signed_out")
	admin := a.setUp(t)
	w := a.do(req{method: "GET", path: "/api/me", cookie: admin})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"groups":["admin"]`) || !strings.Contains(w.Body.String(), `"unit":""`) ||
		strings.Contains(w.Body.String(), "hash") {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	want(t, "unknown endpoint", a.do(req{method: "GET", path: "/api/nope", cookie: admin}), http.StatusNotFound, "not_found")
	if w := a.do(req{method: "GET", path: "/api/workouts", cookie: admin}); strings.TrimSpace(w.Body.String()) != `{"email":"admin@b.c","ok":true,"session":true}` {
		t.Errorf("the app's route: %d %s", w.Code, w.Body)
	}
	want(t, "the app's admin route, no second factor", a.do(req{method: "GET", path: "/api/admin/stats", cookie: admin}), http.StatusForbidden,
		"mfa_setup_required")
}

// Errors keep their kind's status and their code, with the params the UI fills its message with.
func TestErrorStatuses(t *testing.T) {
	a := newApp(t, config{http: accountshttp.Options[user]{UpdateMe: updateMe}})
	admin := a.setUp(t)
	a.enroll(t, admin)
	for i := range 5 {
		w := a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"x@b.c","password":"wrong password"}`})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	want(t, "locked", a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"x@b.c","password":"wrong password"}`}),
		http.StatusTooManyRequests, "account_locked")
	w := a.do(req{method: "PATCH", path: "/api/me", body: `{"name":"` + strings.Repeat("a", 81) + `"}`, cookie: admin})
	want(t, "long name", w, http.StatusBadRequest, "name_too_long")
	if !strings.Contains(w.Body.String(), `"params":{"max":80}`) {
		t.Errorf("params missing: %s", w.Body)
	}
	for _, c := range []struct{ name, code string }{{"a", "invalid_username"}, {"Root", "username_reserved"}} {
		want(t, c.name, a.do(req{method: "PUT", path: "/api/me/username", body: `{"username":"` + c.name + `"}`, cookie: admin}),
			http.StatusBadRequest, c.code)
	}
	if w := a.do(req{method: "PUT", path: "/api/me/username", body: `{"username":"Ada"}`, cookie: admin}); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"username":"ada"`) {
		t.Errorf("set: %d %s", w.Code, w.Body)
	}
	want(t, "unknown user", a.do(req{method: "PUT", path: "/api/admin/users/nope/ban", body: `{"reason":"x"}`, cookie: admin}), http.StatusNotFound, "not_found")
	want(t, "unknown group", a.do(req{method: "PUT", path: "/api/admin/users/x/groups/nope", cookie: admin}), http.StatusBadRequest, "unknown_group")
}

func TestWriteError(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	for err, status := range map[error]int{
		fmt.Errorf("x: %w", accounts.ErrInvalid):  http.StatusBadRequest,
		fmt.Errorf("x: %w", accounts.ErrNotFound): http.StatusNotFound,
		fmt.Errorf("x: %w", accounts.ErrConflict): http.StatusConflict,
		accounts.ErrSignedOut:                     http.StatusUnauthorized,
		accounts.ErrNotAdmin:                      http.StatusForbidden,
		accounts.ErrLocked:                        http.StatusTooManyRequests,
		context.Canceled:                          499,
		errDown:                                   http.StatusInternalServerError,
	} {
		w := httptest.NewRecorder()
		accountshttp.WriteError(w, err, log)
		if w.Code != status {
			t.Errorf("%v: %d, want %d", err, w.Code, status)
		}
	}
	if strings.Count(buf.String(), "level=ERROR") != 1 {
		t.Errorf("only the real failure is logged as an error: %s", buf.String())
	}
}

// The app's error writer answers every error, this package's own too.
func TestAppWritesErrors(t *testing.T) {
	var got []error
	a := newApp(t, config{http: accountshttp.Options[user]{WriteError: func(w http.ResponseWriter, _ *http.Request, err error) {
		got = append(got, err)
		w.WriteHeader(http.StatusTeapot)
	}}})
	a.do(req{method: "POST", path: "/api/auth/login", body: `{`})
	a.do(req{method: "GET", path: "/api/me"})
	a.do(req{method: "POST", path: "/api/auth/login", body: `{}`, header: map[string]string{"Origin": "https://evil.example"}})
	if len(got) != 3 || !strings.HasPrefix(got[0].Error(), "invalid input: invalid JSON body") || !errors.Is(got[1], accounts.ErrSignedOut) ||
		!errors.Is(got[2], accountshttp.ErrCrossOrigin) {
		t.Errorf("errors: %v", got)
	}
}

func TestLoginLimiter(t *testing.T) {
	a := newApp(t, config{})
	var w *httptest.ResponseRecorder
	for i := range 11 {
		// A new email each time: the account lock stays out of it.
		w = a.do(req{method: "POST", path: "/api/auth/login", body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
	}
	want(t, "11th failed sign-in", w, http.StatusTooManyRequests, "too_many_attempts")
}

// A success leaves the IP's failures counted: an attacker with an account of their own would otherwise reset the
// limiter at will and guess forever.
func TestLoginLimiterSurvivesSuccess(t *testing.T) {
	a := newApp(t, config{})
	a.setUp(t)
	fail := func(i int) *httptest.ResponseRecorder {
		return a.do(req{method: "POST", path: "/api/auth/login", body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
	}
	for i := range 9 {
		want(t, fmt.Sprint("failure ", i), fail(i), http.StatusUnauthorized, "invalid_credentials")
	}
	ok := `{"email":"admin@b.c","password":"` + pw + `"}`
	if w := a.do(req{method: "POST", path: "/api/auth/login", body: ok}); w.Code != http.StatusOK {
		t.Fatalf("own account: %d %s", w.Code, w.Body)
	}
	want(t, "10th failure", fail(9), http.StatusUnauthorized, "invalid_credentials")
	want(t, "after 10 failures, even the right password", a.do(req{method: "POST", path: "/api/auth/login", body: ok}),
		http.StatusTooManyRequests, "too_many_attempts")
}

// Without the client's IP (a proxy setup gone wrong), a sign-in fails closed: the per-network lock can't count it.
func TestNoClientIP(t *testing.T) {
	a := newApp(t, config{})
	a.setUp(t)
	hr := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":"admin@b.c","password":"`+pw+`"}`))
	hr.Header.Set("Content-Type", "application/json")
	hr.RemoteAddr = ""
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, hr)
	want(t, "no IP", w, http.StatusInternalServerError, "internal")
	if cookieOf(w, "_session") != nil {
		t.Error("signed in without an IP")
	}
}

// Sign-in gives the browser a device cookie, which lets it through the lock that failures from many networks put on
// an email: the owner isn't locked out of their own browser.
func TestDeviceCookie(t *testing.T) {
	a := newApp(t, config{})
	w := a.do(req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","password":"` + pw + `"}`})
	device := cookieOf(w, "_device")
	if device == nil || !device.HttpOnly || device.SameSite != http.SameSiteLaxMode || device.MaxAge != int(accounts.DeviceTTL.Seconds()) {
		t.Fatalf("device cookie = %+v", device)
	}
	for i := range 20 {
		w := a.do(req{method: "POST", path: "/api/auth/login", remote: fmt.Sprintf("203.0.113.%d:1234", i+1),
			body: `{"email":"admin@b.c","password":"wrong password"}`})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	ok := `{"email":"admin@b.c","password":"` + pw + `"}`
	want(t, "another browser", a.do(req{method: "POST", path: "/api/auth/login", body: ok}), http.StatusTooManyRequests, "account_locked")
	if w := a.do(req{method: "POST", path: "/api/auth/login", body: ok, header: with(device)}); w.Code != http.StatusOK {
		t.Errorf("known device: %d %s", w.Code, w.Body)
	}
}

// An IPv6 subscriber holds a whole /64: its addresses share one count.
func TestLoginLimiterIPv6Network(t *testing.T) {
	a := newApp(t, config{})
	for i := range 10 {
		w := a.do(req{method: "POST", path: "/api/auth/login", remote: fmt.Sprintf("[2001:db8:1:2::%x]:1234", i+1),
			body: fmt.Sprintf(`{"email":"a%d@b.c","password":"wrong password"}`, i)})
		want(t, fmt.Sprint("failure ", i), w, http.StatusUnauthorized, "invalid_credentials")
	}
	want(t, "same /64", a.do(req{method: "POST", path: "/api/auth/login", remote: "[2001:db8:1:2:ffff::1]:1234",
		body: `{"email":"z@b.c","password":"wrong password"}`}), http.StatusTooManyRequests, "too_many_attempts")
	want(t, "another /64", a.do(req{method: "POST", path: "/api/auth/login", remote: "[2001:db8:1:3::1]:1234",
		body: `{"email":"z@b.c","password":"wrong password"}`}), http.StatusUnauthorized, "invalid_credentials")
}

// Asking for reset emails is limited per IP whether or not the email has an account.
func TestForgotLimiter(t *testing.T) {
	a := newApp(t, config{mail: true})
	a.setUp(t)
	for i := range 5 {
		w := a.do(req{method: "POST", path: "/api/auth/password/forgot", body: fmt.Sprintf(`{"email":"a%d@b.c"}`, i)})
		if w.Code != http.StatusNoContent {
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body)
		}
	}
	want(t, "6th", a.do(req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"admin@b.c"}`}), http.StatusTooManyRequests, "too_many_attempts")
	if a.svc.Wait(); len(a.mailer.Sent) != 0 {
		t.Errorf("sent %v", a.mailer.Sent)
	}
	off := newApp(t, config{})
	want(t, "email off", off.do(req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"admin@b.c"}`}), http.StatusBadRequest, "email_disabled")
}

// A mail server down answers the same as an unknown email: a 500 would tell which emails have an account.
func TestForgotMailServerDown(t *testing.T) {
	a := newApp(t, config{mail: true})
	a.mailer.Failing = true
	a.setUp(t)
	for _, email := range []string{"admin@b.c", "nobody@b.c"} {
		if w := a.do(req{method: "POST", path: "/api/auth/password/forgot", body: `{"email":"` + email + `"}`}); w.Code != http.StatusNoContent {
			t.Errorf("%s: %d %s", email, w.Code, w.Body)
		}
	}
}

// The app adds its own fields to the state and its own settings to PATCH /api/me, with its own errors.
func TestAppHooks(t *testing.T) {
	a := newApp(t, config{http: accountshttp.Options[user]{UpdateMe: updateMe, State: func(_ context.Context, st accounts.State[user]) any {
		return struct {
			accounts.State[user]
			Plates bool `json:"plates"`
		}{st, true}
	}}})
	if w := a.do(req{method: "GET", path: "/api/auth/state"}); !strings.Contains(w.Body.String(), `"setupRequired":true`) ||
		!strings.Contains(w.Body.String(), `"plates":true`) {
		t.Errorf("state: %s", w.Body)
	}
	admin := a.setUp(t)
	if w := a.do(req{method: "PATCH", path: "/api/me", body: `{"unit":"lb","name":"Ada"}`, cookie: admin}); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"unit":"lb"`) || !strings.Contains(w.Body.String(), `"name":"Ada"`) {
		t.Errorf("update: %d %s", w.Code, w.Body)
	}
	want(t, "the app's error", a.do(req{method: "PATCH", path: "/api/me", body: `{"unit":"stone"}`, cookie: admin}), http.StatusBadRequest, "invalid_unit")
	want(t, "unknown field", a.do(req{method: "PATCH", path: "/api/me", body: `{"plates":1}`, cookie: admin}), http.StatusBadRequest, "invalid_body")
}

func TestMountNeedsACookieName(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	accountshttp.Mount[user](http.NewServeMux(), nil, accountshttp.Options[user]{})
}
