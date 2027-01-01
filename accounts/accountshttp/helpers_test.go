package accountshttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

const pw = "correct horse"

// user stands for an app's user type: the account and the app's own settings.
type user struct {
	accounts.Account
	Unit string `json:"unit"`
}

func account(u *user) *accounts.Account { return &u.Account }

// errUnit is the app's own error, from its PATCH /api/me.
var errUnit = &accounts.Error{Kind: accounts.ErrInvalid, Code: "invalid_unit", Msg: "unit must be kg or lb"}

// app is an app on the module: the account routes, and its own beside them behind the same session check.
type app struct {
	svc    *accounts.Service[user]
	repo   *accountstest.Fake[user]
	clock  *accountstest.Clock
	mailer *accountstest.Mailer
	fed    *accountstest.Federation
	srv    *accountshttp.Server[user]
	h      http.Handler
	secure bool
}

// config is how a test's app is set up: mail on, HTTPS, and its options for the module and the routes.
type config struct {
	mail, secure bool
	opts         accounts.Options[user]
	http         accountshttp.Options[user]
	// person is someone kipitid's sync brought, the home provider being kipitid then.
	person string
}

func newApp(t *testing.T, c config) *app {
	t.Helper()
	clock := accountstest.NewClock()
	a := &app{repo: accountstest.NewFake(account, clock.Now), clock: clock, mailer: &accountstest.Mailer{}, fed: &accountstest.Federation{},
		secure: c.secure}
	o := c.opts
	o.Account, o.Hasher, o.Now, o.Name, o.Usernames, o.SetupToken, o.AppURL = account, accountstest.Hasher{}, clock.Now, "kipitfit", true,
		"setup", "http://example.com"
	o.Secrets, o.Passkeys, o.Providers, o.Federation, o.ProviderCallback = accountstest.Secrets{}, &accountstest.WebAuthn{}, a.repo, a.fed,
		accountshttp.CallbackPath
	if c.mail {
		o.Mailer = a.mailer
	}
	if c.person != "" {
		a.repo.AddProvider(*o.Home)
		k := accountstest.NewKipitid(a.repo)
		k.Sync(o.Home.Issuer, c.person, "")
		o.Kipitid = k
	}
	a.svc = accounts.New[user](a.repo, o)
	if err := a.svc.InitAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.svc.Wait)
	h := c.http
	h.Cookie, h.Secure = "kipitfit", c.secure
	h.Public = append(h.Public, "GET /api/health")
	if h.Log == nil {
		h.Log = slog.New(slog.NewTextHandler(testWriter{t}, nil))
	}
	mux := http.NewServeMux()
	a.srv = accountshttp.Mount(mux, a.svc, h)
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /api/workouts", a.mine)
	mux.HandleFunc("GET /api/admin/stats", a.mine)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		accountshttp.WriteError(w, accounts.ErrNotFound, nil)
	})
	a.h = a.srv.Protect(mux)
	return a
}

// mine is an app's own route: it answers who is signed in.
func (a *app) mine(w http.ResponseWriter, r *http.Request) {
	u, sess, ok := a.srv.User(r)
	_ = json.NewEncoder(w).Encode(map[string]any{"email": u.Email, "session": sess.ID != "", "ok": ok})
}

// updateMe is the app's PATCH /api/me: the name, and its own unit.
func updateMe(_ context.Context, me user, decode func(any) error) (user, error) {
	var p struct {
		Name *string `json:"name"`
		Unit *string `json:"unit"`
	}
	if err := decode(&p); err != nil {
		return user{}, err
	}
	if p.Name != nil {
		if len([]rune(*p.Name)) > accounts.MaxName {
			return user{}, accounts.ErrNameTooLong
		}
		me.Name = *p.Name
	}
	if p.Unit != nil {
		if *p.Unit != "kg" && *p.Unit != "lb" {
			return user{}, errUnit
		}
		me.Unit = *p.Unit
	}
	return me, nil
}

type req struct {
	method, path, body, cookie string
	header                     map[string]string
	// remote is the client's address, httptest's 192.0.2.1:1234 when empty.
	remote string
}

// name is a cookie's name as the app sets it.
func (a *app) name(suffix string) string {
	if a.secure {
		return "__Host-kipitfit" + suffix
	}
	return "kipitfit" + suffix
}

// do sends a request as from http://example.com (httptest's host), JSON when it has a body; cookie is the session.
func (a *app) do(r req) *httptest.ResponseRecorder {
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
		hr.AddCookie(&http.Cookie{Name: a.name("_session"), Value: r.cookie})
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, hr)
	return w
}

func code(w *httptest.ResponseRecorder) string {
	var e accountshttp.Body
	_ = json.Unmarshal(w.Body.Bytes(), &e)
	return e.Code
}

func want(t *testing.T, what string, w *httptest.ResponseRecorder, status int, c string) {
	t.Helper()
	if w.Code != status || code(w) != c {
		t.Fatalf("%s: %d %s, want %d %q", what, w.Code, w.Body, status, c)
	}
}

func cookieOf(w *httptest.ResponseRecorder, suffix string) *http.Cookie {
	res := w.Result()
	defer res.Body.Close()
	for _, c := range res.Cookies() {
		if strings.HasSuffix(c.Name, "kipitfit"+suffix) {
			return c
		}
	}
	return nil
}

func sessionOf(t *testing.T, w *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	c := cookieOf(w, "_session")
	if c == nil {
		t.Fatalf("no session cookie: %d %s", w.Code, w.Body)
	}
	return c
}

// with is the header carrying cookie c.
func with(c *http.Cookie) map[string]string {
	return map[string]string{"Cookie": c.Name + "=" + c.Value}
}

// setUp creates the admin and returns their session token.
func (a *app) setUp(t *testing.T) string {
	t.Helper()
	w := a.do(req{method: "POST", path: "/api/auth/setup", body: `{"setupToken":"setup","email":"admin@b.c","username":"admin.b","name":"Admin","password":"` + pw + `"}`})
	if w.Code != http.StatusCreated {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	return sessionOf(t, w).Value
}

// enroll turns TOTP on for the session's account and returns the secret and recovery codes; the session has then
// passed it.
func (a *app) enroll(t *testing.T, session string) (string, []string) {
	t.Helper()
	w := a.do(req{method: "POST", path: "/api/me/totp", body: `{"password":"` + pw + `"}`, cookie: session})
	var setup accounts.TOTPSetup
	if err := json.Unmarshal(w.Body.Bytes(), &setup); err != nil || w.Code != http.StatusOK {
		t.Fatalf("begin TOTP: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "PUT", path: "/api/me/totp", body: `{"code":"` + accounts.TOTPCode(setup.Secret, a.clock.Now()) + `"}`, cookie: session})
	var codes struct{ RecoveryCodes []string }
	if err := json.Unmarshal(w.Body.Bytes(), &codes); err != nil || w.Code != http.StatusOK || len(codes.RecoveryCodes) != 10 {
		t.Fatalf("enable TOTP: %d %s", w.Code, w.Body)
	}
	return setup.Secret, codes.RecoveryCodes
}

// user is the account of a session.
func (a *app) user(t *testing.T, session string) user {
	t.Helper()
	u, _, err := a.svc.Authenticate(context.Background(), session)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// ctx is a request's context, as Protect makes it.
var ctx = accounts.WithClient(context.Background(), accounts.Client{IP: "192.0.2.1"})

func tokenOf(link string) string {
	_, fragment, _ := strings.Cut(link, "#")
	q, _ := url.ParseQuery(fragment)
	return q.Get("token")
}

var errDown = errors.New("down")

// testWriter logs to the test, which shows it when the test fails.
type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Helper()
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}
