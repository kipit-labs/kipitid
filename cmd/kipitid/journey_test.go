package main

// End-to-end journeys: the real wire() over HTTP on a real SQLite database, the way the browser uses the API.
// Only email is faked.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

const (
	setupToken = "setup-token"
	password   = "correct horse battery"
)

type testApp struct {
	url  string
	cfg  config.Config
	mail *fakeMail
	// wait returns once the emails sent in the background are out.
	wait  func()
	clock *testClock
	// recovery is the unused recovery codes of each account with an authenticator app, by email.
	recovery map[string][]string
}

// testClock is kipitid's time in a journey: the real time, moved ahead by the test alone. It runs, so the OpenID
// Connect provider (on the real clock) and the accounts agree on what came first.
type testClock struct {
	mu     sync.Mutex
	offset time.Duration
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Add(c.offset)
}

// advance moves the clock; a TOTP code of the next step needs 30 seconds.
func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.offset += d
}

type mail struct{ to, subject, body string }

// fakeMail records the emails kipitid sends.
type fakeMail struct {
	mu   sync.Mutex
	sent []mail
}

func (f *fakeMail) Send(_ context.Context, to, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, mail{to, subject, body})
	return nil
}

var linkRe = regexp.MustCompile(`http://kipitid\.test/\S+`)

// lastLink is the link in the last email sent to to.
func (a *testApp) lastLink(t *testing.T, to string) string {
	t.Helper()
	a.wait()
	a.mail.mu.Lock()
	defer a.mail.mu.Unlock()
	for i := len(a.mail.sent) - 1; i >= 0; i-- {
		if m := a.mail.sent[i]; m.to == to {
			return linkRe.FindString(m.body)
		}
	}
	t.Fatalf("no email to %s", to)
	return ""
}

// newTestApp serves wire() on a fresh database, with email off unless set turns it on.
func newTestApp(t *testing.T, set func(*config.Config)) *testApp {
	t.Helper()
	ctx := context.Background()
	cfg := config.Config{SetupToken: setupToken, AppURL: "http://kipitid.test", DataDir: t.TempDir(), SecretKey: secretKey}
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if set != nil {
		set(&cfg)
	}
	app := &testApp{mail: &fakeMail{}, cfg: cfg, clock: &testClock{}}
	var m domain.Mailer
	if cfg.SMTP != nil {
		m = app.mail
	}
	h, svc, err := wire(ctx, cfg, st, m, nil, app.clock.now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	app.wait = svc.Wait
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	app.url = srv.URL
	return app
}

func withMail(c *config.Config) {
	c.SMTP = &config.SMTP{Host: "mail.test", Port: 25, From: "id@kipitid.test"}
}

// transport sends every request to the test server, whatever its host: kipitid is reached as http://kipitid.test.
func (a *testApp) transport() http.RoundTripper {
	addr := strings.TrimPrefix(a.url, "http://")
	return &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
}

// client is one browser: it keeps its session cookie. totp is its account's authenticator app, once set up.
type client struct {
	t    *testing.T
	base string
	http *http.Client
	ua   string
	totp string
	// used is the last code of totp it passed.
	used string
	app  *testApp
	// clientID and secret, when set, are an app's credentials it sends (HTTP Basic).
	clientID, secret string
	// bearer, when set, goes as its bearer token (the provision API's secret).
	bearer string
}

func (a *testApp) client(t *testing.T) *client {
	jar, _ := cookiejar.New(nil)
	// Links to kipitid's own URL (http://kipitid.test) reach the test server too.
	return &client{t: t, base: a.url, http: &http.Client{Jar: jar, Transport: a.transport()}, ua: "Mozilla/5.0 (X11; Linux x86_64) Firefox/131.0", app: a}
}

type response struct {
	status int
	body   []byte
	header http.Header
}

func (r response) String() string { return string(r.body) }

// code is the error code of an error response.
func (r response) code() string {
	var e struct{ Code string }
	_ = json.Unmarshal(r.body, &e)
	return e.Code
}

// do sends body (JSON-encoded unless a string) and decodes a 2xx answer into out.
func (c *client) do(method, path string, body, out any) response {
	c.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			c.t.Fatal(err)
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+path, rd)
	if err != nil {
		c.t.Fatal(err)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", c.ua)
	if c.clientID != "" {
		req.SetBasicAuth(c.clientID, c.secret)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	r := response{status: res.StatusCode, body: raw, header: res.Header}
	if out != nil && res.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("%s %s: decode %v: %s", method, path, err, raw)
		}
	}
	return r
}

var usernames atomic.Int64

// fresh is a username no other test account has.
func fresh() string { return fmt.Sprintf("user%d", usernames.Add(1)) }

// want fails the test unless r has status (and, for an error, code).
func want(t *testing.T, what string, r response, status int, code ...string) {
	t.Helper()
	if r.status != status || len(code) > 0 && r.code() != code[0] {
		t.Fatalf("%s: %d %s, want %d %v", what, r.status, r, status, code)
	}
}

// setUp creates the first admin, who sets up an authenticator app as admins must, and returns their signed-in client.
func (a *testApp) setUp(t *testing.T) *client {
	t.Helper()
	admin := a.client(t)
	want(t, "setup", admin.do("POST", "/api/auth/setup",
		map[string]string{"setupToken": setupToken, "email": "admin@kipitid.test", "name": "Admin", "username": "admin.k", "password": password}, nil), http.StatusCreated)
	a.enroll(t, admin)
	return admin
}

// enroll sets up an authenticator app on c's account and returns the recovery codes; the session has passed it.
func (a *testApp) enroll(t *testing.T, c *client) []string {
	t.Helper()
	var setup struct{ Secret, URI string }
	want(t, "begin TOTP", c.do("POST", "/api/me/totp", map[string]string{"password": password}, &setup), http.StatusOK)
	c.totp = setup.Secret
	var codes struct{ RecoveryCodes []string }
	c.used = a.code(c)
	want(t, "enable TOTP", c.do("PUT", "/api/me/totp", map[string]string{"code": c.used}, &codes), http.StatusOK)
	var me struct{ Email string }
	want(t, "me", c.do("GET", "/api/me", nil, &me), http.StatusOK)
	if a.recovery == nil {
		a.recovery = map[string][]string{}
	}
	a.recovery[me.Email] = slices.Clone(codes.RecoveryCodes)
	return codes.RecoveryCodes
}

// code is the code c's authenticator app shows now. A code works once: move the clock 30 seconds before the next.
func (a *testApp) code(c *client) string { return auth.TOTPCode(c.totp, a.clock.now()) }

// tokenIn is the token of a link kipitid handed out.
func tokenIn(t *testing.T, link string) string {
	t.Helper()
	_, token, ok := strings.Cut(link, "#token=")
	if !ok || !strings.HasPrefix(link, "http://kipitid.test/") {
		t.Fatalf("link %q", link)
	}
	return token
}

// invite has admin invite email and returns the invite's id and token.
func invite(t *testing.T, admin *client, email string) (id, token string) {
	t.Helper()
	var inv struct{ ID, Link string }
	want(t, "invite", admin.do("POST", "/api/admin/invites", map[string]string{"email": email}, &inv), http.StatusCreated)
	return inv.ID, tokenIn(t, inv.Link)
}

// join invites email and accepts the invite in a new client.
func (a *testApp) join(t *testing.T, admin *client, email, name string) *client {
	t.Helper()
	_, token := invite(t, admin, email)
	c := a.client(t)
	want(t, "accept invite", c.do("POST", "/api/invites/accept", map[string]string{"token": token, "name": name, "username": fresh(), "password": password}, nil), http.StatusCreated)
	return c
}

type user struct {
	ID, Email, Name, Username, Language, Unit, Visibility, BanReason string
	Groups                                                           []string
	BannedAt, LastSignInAt                                           *string
	MFA                                                              bool
}

func (c *client) me() user {
	c.t.Helper()
	var u user
	want(c.t, "me", c.do("GET", "/api/me", nil, &u), http.StatusOK)
	return u
}

// sessionID is the id of the client's kipitid session: the sid of the ID tokens it signs in to apps with.
func (c *client) sessionID() string {
	c.t.Helper()
	var list []session
	want(c.t, "sessions", c.do("GET", "/api/me/sessions", nil, &list), http.StatusOK)
	for _, s := range list {
		if s.Current {
			return s.ID
		}
	}
	c.t.Fatal("no current session")
	return ""
}

// A fresh instance needs the setup token for its first admin, who then invites people; invites work once, can be
// revoked, and sessions end on sign-out.
func TestJourneyAccounts(t *testing.T) {
	app := newTestApp(t, nil)
	anon := app.client(t)

	var state struct {
		SetupRequired, EmailEnabled bool
		User                        *user
	}
	anon.do("GET", "/api/auth/state", nil, &state)
	if !state.SetupRequired || state.User != nil || state.EmailEnabled {
		t.Fatalf("fresh state = %+v", state)
	}
	want(t, "setup with a wrong token", anon.do("POST", "/api/auth/setup",
		map[string]string{"setupToken": "guess", "email": "x@kipitid.test", "name": "X", "password": password}, nil), http.StatusUnauthorized, "wrong_setup_token")

	admin := app.setUp(t)
	want(t, "second setup", anon.do("POST", "/api/auth/setup",
		map[string]string{"setupToken": setupToken, "email": "x@kipitid.test", "name": "X", "password": password}, nil), http.StatusBadRequest, "setup_done")
	admin.do("GET", "/api/auth/state", nil, &state)
	if state.SetupRequired || state.User == nil || len(state.User.Groups) != 1 || state.User.Groups[0] != "admin" {
		t.Fatalf("admin state = %+v", state)
	}

	_, token := invite(t, admin, "ana@kipitid.test")
	ana := app.client(t)
	var preview struct{ Email string }
	want(t, "preview", ana.do("POST", "/api/invites/preview", map[string]string{"token": token}, &preview), http.StatusOK)
	if preview.Email != "ana@kipitid.test" {
		t.Fatalf("preview = %+v", preview)
	}
	// Opened again, as on a reload: the log keeps the first opening only.
	want(t, "preview again", ana.do("POST", "/api/invites/preview", map[string]string{"token": token}, nil), http.StatusOK)
	opened := 0
	for _, e := range audit(t, admin) {
		if e.Kind == "invite_opened" && e.Email == "ana@kipitid.test" {
			opened++
		}
	}
	if opened != 1 {
		t.Errorf("invite_opened logged %d times, want 1", opened)
	}
	want(t, "short password", ana.do("POST", "/api/invites/accept", map[string]string{"token": token, "name": "Ana", "username": fresh(), "password": "short"}, nil),
		http.StatusBadRequest, "password_too_short")
	want(t, "the admin's username", ana.do("POST", "/api/invites/accept", map[string]string{"token": token, "name": "Ana", "username": "admin.k",
		"password": password}, nil), http.StatusConflict, "username_taken")
	want(t, "accept", ana.do("POST", "/api/invites/accept", map[string]string{"token": token, "name": "Ana", "username": "Ana.K", "password": password}, nil), http.StatusCreated)
	want(t, "accept twice", app.client(t).do("POST", "/api/invites/accept", map[string]string{"token": token, "name": "Eve", "username": fresh(), "password": password}, nil),
		http.StatusBadRequest, "invalid_invite")
	want(t, "preview used", app.client(t).do("POST", "/api/invites/preview", map[string]string{"token": token}, nil), http.StatusBadRequest, "invalid_invite")

	me := ana.me()
	if me.Email != "ana@kipitid.test" || me.Name != "Ana" || me.Username != "ana.k" || len(me.Groups) != 0 || me.Unit != "kg" || me.Visibility != "friends" {
		t.Fatalf("me = %+v", me)
	}
	want(t, "profile", ana.do("PATCH", "/api/me", map[string]string{"unit": "lb", "language": "fr", "visibility": "public", "name": "Ana B"}, &me), http.StatusOK)
	if me.Unit != "lb" || me.Language != "fr" || me.Visibility != "public" || me.Name != "Ana B" {
		t.Errorf("profile = %+v", me)
	}
	want(t, "bad visibility", ana.do("PATCH", "/api/me", map[string]string{"visibility": "everyone"}, nil), http.StatusBadRequest, "invalid_visibility")
	want(t, "invite as a member", ana.do("POST", "/api/admin/invites", map[string]string{"email": "bo@kipitid.test"}, nil), http.StatusForbidden, "admin_only")

	id, token := invite(t, admin, "bo@kipitid.test")
	var pending []struct{ ID, Email string }
	admin.do("GET", "/api/admin/invites", nil, &pending)
	if len(pending) != 1 || pending[0].ID != id {
		t.Fatalf("pending invites = %+v", pending)
	}
	want(t, "revoke", admin.do("DELETE", "/api/admin/invites/"+id, nil, nil), http.StatusNoContent)
	want(t, "accept revoked", app.client(t).do("POST", "/api/invites/accept", map[string]string{"token": token, "name": "Bo", "username": fresh(), "password": password}, nil),
		http.StatusBadRequest, "invalid_invite")
	want(t, "preview revoked", app.client(t).do("POST", "/api/invites/preview", map[string]string{"token": token}, nil), http.StatusBadRequest, "invalid_invite")

	want(t, "logout", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	want(t, "me signed out", ana.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "wrong password", ana.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": "not the password"}, nil),
		http.StatusUnauthorized, "invalid_credentials")
	want(t, "login", ana.do("POST", "/api/auth/login", map[string]string{"email": "ANA@kipitid.test", "password": password}, nil), http.StatusOK)
	if me := ana.me(); me.Unit != "lb" {
		t.Errorf("profile lost across sessions: %+v", me)
	}
}

// Sign-up is by invite only unless the hoster turns registration on; then anyone signs up once the admin exists.
func TestJourneyRegistration(t *testing.T) {
	body := map[string]string{"email": "zoe@kipitid.test", "name": "Zoé", "username": "zoe", "password": password}
	var state struct{ RegistrationOpen bool }

	closed := newTestApp(t, nil)
	closed.setUp(t)
	anon := closed.client(t)
	anon.do("GET", "/api/auth/state", nil, &state)
	if state.RegistrationOpen {
		t.Errorf("registration open by default")
	}
	want(t, "register, invite only", anon.do("POST", "/api/auth/register", body, nil), http.StatusForbidden, "registration_closed")

	open := newTestApp(t, func(c *config.Config) { c.RegistrationEnabled = true })
	zoe := open.client(t)
	want(t, "register before setup", zoe.do("POST", "/api/auth/register", body, nil), http.StatusForbidden, "registration_closed")
	admin := open.setUp(t)
	zoe.do("GET", "/api/auth/state", nil, &state)
	if !state.RegistrationOpen {
		t.Errorf("registration closed with it on")
	}
	want(t, "register", zoe.do("POST", "/api/auth/register", body, nil), http.StatusCreated)
	if me := zoe.me(); me.Email != "zoe@kipitid.test" || me.Name != "Zoé" || len(me.Groups) != 0 {
		t.Errorf("me = %+v", me)
	}
	want(t, "register twice", open.client(t).do("POST", "/api/auth/register", body, nil), http.StatusConflict, "email_taken")
	open.join(t, admin, "ana@kipitid.test", "Ana")
}
