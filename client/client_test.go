package client_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

const (
	clientID = "fit"
	secret   = "fit-secret-0123456789abcdef"
)

// fakeApp records what the client handed it; signInErr makes SignIn fail.
type fakeApp struct {
	mu        sync.Mutex
	signedIn  []client.Identity
	failed    []error
	signInErr error
}

func (a *fakeApp) SignIn(w http.ResponseWriter, _ *http.Request, id client.Identity) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.signInErr != nil {
		return a.signInErr
	}
	a.signedIn = append(a.signedIn, id)
	http.SetCookie(w, &http.Cookie{Name: "app_session", Value: id.Subject, Path: "/"})
	return nil
}

func (a *fakeApp) Failed(w http.ResponseWriter, _ *http.Request, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failed = append(a.failed, err)
	http.Error(w, err.Error(), http.StatusBadRequest)
}

func (a *fakeApp) lastFailure(t *testing.T) error {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.failed) == 0 {
		t.Fatal("no failure")
	}
	return a.failed[len(a.failed)-1]
}

type env struct {
	idp    *clienttest.Provider
	app    *fakeApp
	c      *client.Client
	appURL string
}

// newEnv serves the client's routes on an app, with the fake provider as issuer unless issuer says otherwise.
func newEnv(t *testing.T, issuer ...string) *env {
	t.Helper()
	e := &env{idp: clienttest.New(t, clientID, secret), app: &fakeApp{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+client.StartPath, func(w http.ResponseWriter, r *http.Request) { e.c.Start(w, r) })
	mux.HandleFunc("GET "+client.CallbackPath, func(w http.ResponseWriter, r *http.Request) { e.c.Callback(w, r) })
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "page "+r.URL.Path) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	e.appURL = srv.URL
	iss := e.idp.URL
	if len(issuer) > 0 {
		iss = issuer[0]
	}
	e.c = client.New(client.Config{Issuer: iss, ClientID: clientID, ClientSecret: secret, AppURL: srv.URL + "/"}, e.app)
	return e
}

// browser follows redirects, stopping at the app's callback when stop is set.
func browser(t *testing.T, stop bool) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if stop && req.URL.Path == client.CallbackPath {
			return http.ErrUseLastResponse
		}
		return nil
	}}
}

// get GETs u in b and returns the URL it ended at, and the Location it stopped at ("" when it didn't).
func get(t *testing.T, b *http.Client, u string) (at *url.URL, location string) {
	t.Helper()
	res, err := b.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	return res.Request.URL, res.Header.Get("Location")
}

var ana = clienttest.User{Subject: "ana-sub", Email: "ana@example.com", Name: "Ana", Username: "ana", Groups: []string{"other:admin"}, SID: "ana-sid",
	AMR: []string{"pwd", "otp", "mfa"}}

// Someone signed in at the provider signs in to the app at once and lands on the page they started from.
func TestSignIn(t *testing.T) {
	e := newEnv(t)
	e.idp.SignIn(&ana)
	at, _ := get(t, browser(t, false), e.appURL+client.StartPath+"?next=/workouts%3Fpage%3D2")
	if at.Path != "/workouts" || at.RawQuery != "page=2" {
		t.Fatalf("landed on %s", at)
	}
	if len(e.app.signedIn) != 1 {
		t.Fatalf("signed in %d times, failures %v", len(e.app.signedIn), e.app.failed)
	}
	id := e.app.signedIn[0]
	if id.Subject != "ana-sub" || id.Email != "ana@example.com" || id.Name != "Ana" || id.Username != "ana" || id.EmailVerified || id.Admin || id.IDToken == "" ||
		id.SID != "ana-sid" || !id.MFA {
		t.Errorf("identity = %+v", id)
	}
}

// An ID token whose amr has no "mfa", or no amr, says no second factor passed.
func TestSignInWithoutAMR(t *testing.T) {
	for _, amr := range [][]string{nil, {"pwd"}, {"ext"}} {
		e := newEnv(t)
		e.idp.SignIn(&clienttest.User{Subject: "s", Email: "s@example.com", AMR: amr})
		get(t, browser(t, false), e.appURL+client.StartPath)
		if len(e.app.signedIn) != 1 || e.app.signedIn[0].MFA {
			t.Errorf("amr %v: signed in %+v, failed %v", amr, e.app.signedIn, e.app.failed)
		}
	}
}

// admin everywhere, or of this app only, makes an admin; another app's admin doesn't.
func TestSignInAdmin(t *testing.T) {
	for _, tc := range []struct {
		groups []string
		admin  bool
	}{
		{nil, false},
		{[]string{"admin"}, true},
		{[]string{"fit:admin"}, true},
		{[]string{"trek:admin", "fit:member"}, false},
	} {
		e := newEnv(t)
		e.idp.SignIn(&clienttest.User{Subject: "s", Email: "s@example.com", Groups: tc.groups})
		get(t, browser(t, false), e.appURL+client.StartPath)
		if len(e.app.signedIn) != 1 || e.app.signedIn[0].Admin != tc.admin {
			t.Errorf("groups %v: signed in %+v, failed %v", tc.groups, e.app.signedIn, e.app.failed)
		}
	}
}

// A next that leaves the app lands on its home page.
// Control characters too: browsers drop a tab from "/\t/evil.example", leaving "//evil.example".
func TestSignInStaysOnTheApp(t *testing.T) {
	var query []string
	for _, next := range []string{"https://evil.example", "//evil.example/x", "/\\evil.example", "workouts", "/\t/evil.example",
		"/\v/evil.example", "/\x7f/evil.example", "/x\\y"} {
		query = append(query, url.QueryEscape(next))
	}
	for _, q := range append(query, "/%09/evil.example", "/%0d%0a/evil.example") { // as a browser sends them, unescaped
		e := newEnv(t)
		e.idp.SignIn(&ana)
		if at, _ := get(t, browser(t, false), e.appURL+client.StartPath+"?next="+q); at.String() != e.appURL+"/" {
			t.Errorf("next %q landed on %s", q, at)
		}
	}
}

// callback starts a sign-in in b and returns the app's callback URL the provider sent it to.
func callback(t *testing.T, e *env, b *http.Client) *url.URL {
	t.Helper()
	at, location := get(t, b, e.appURL+client.StartPath)
	loc, err := url.Parse(location)
	if err != nil || loc.Path != client.CallbackPath {
		t.Fatalf("stopped at %s (%q)", at, location)
	}
	return loc
}

func wantFailure(t *testing.T, e *env, want error) {
	t.Helper()
	if len(e.app.signedIn) != 0 {
		t.Errorf("signed in: %+v", e.app.signedIn)
	}
	if err := e.app.lastFailure(t); !errors.Is(err, want) {
		t.Errorf("failure = %v, want %v", err, want)
	}
}

// A response the browser can't vouch for, or the provider's own refusal, signs no one in.
func TestCallbackRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		// edit changes the callback URL; nil keeps it.
		edit func(q url.Values)
		// other sends the callback from another browser, with no sign-in cookie.
		other bool
		want  error
	}{
		{"from another browser", nil, true, client.ErrExpired},
		{"another state", func(q url.Values) { q.Set("state", "forged") }, false, client.ErrExpired},
		{"another issuer", func(q url.Values) { q.Set("iss", "https://evil.example") }, false, client.ErrRefused},
		{"no issuer", func(q url.Values) { q.Del("iss") }, false, client.ErrRefused},
		{"a forged code", func(q url.Values) { q.Set("code", "forged") }, false, client.ErrRefused},
		{"an error", func(q url.Values) { q.Del("code"); q.Set("error", "access_denied") }, false, client.ErrRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.idp.SignIn(&ana)
			b := browser(t, true)
			u := callback(t, e, b)
			if tc.edit != nil {
				q := u.Query()
				tc.edit(q)
				u.RawQuery = q.Encode()
			}
			if tc.other {
				b = browser(t, true)
			}
			get(t, b, u.String())
			wantFailure(t, e, tc.want)
		})
	}
}

// A callback is used once: the browser's sign-in cookie is gone after it.
func TestCallbackOnce(t *testing.T) {
	e := newEnv(t)
	e.idp.SignIn(&ana)
	b := browser(t, true)
	u := callback(t, e, b)
	get(t, b, u.String())
	get(t, b, u.String())
	if len(e.app.signedIn) != 1 {
		t.Fatalf("signed in %d times", len(e.app.signedIn))
	}
	if err := e.app.lastFailure(t); !errors.Is(err, client.ErrExpired) {
		t.Errorf("second use: %v", err)
	}
}

// Signed out at the provider: login_required comes back, the app is told.
func TestSignInSignedOutAtProvider(t *testing.T) {
	e := newEnv(t)
	get(t, browser(t, false), e.appURL+client.StartPath)
	wantFailure(t, e, client.ErrRefused)
}

// ID tokens that aren't for this sign-in, this app or from this provider are refused.
func TestBadIDTokens(t *testing.T) {
	for name, tamper := range map[string]func(map[string]any){
		"another nonce":    func(c map[string]any) { c["nonce"] = "other" },
		"another audience": func(c map[string]any) { c["aud"] = "trek" },
		"another issuer":   func(c map[string]any) { c["iss"] = "https://evil.example" },
		"expired":          func(c map[string]any) { c["exp"] = 1 },
		"bad claims":       func(c map[string]any) { c["email_verified"] = map[string]any{} },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.idp.SignIn(&ana)
			e.idp.Tamper(tamper)
			get(t, browser(t, false), e.appURL+client.StartPath)
			wantFailure(t, e, client.ErrRefused)
		})
	}
}

// The app refusing the person (an email already used, say) fails the sign-in with the app's error.
func TestSignInAppRefuses(t *testing.T) {
	e := newEnv(t)
	e.idp.SignIn(&ana)
	e.app.signInErr = errors.New("email taken")
	get(t, browser(t, false), e.appURL+client.StartPath)
	wantFailure(t, e, e.app.signInErr)
}

// A provider that is down fails the sign-in, and works once it is back: discovery isn't kept failed.
func TestProviderUnavailable(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	e := newEnv(t, down.URL)
	get(t, browser(t, false), e.appURL+client.StartPath)
	wantFailure(t, e, client.ErrUnavailable)
	if _, err := e.c.SignOutURL(context.Background(), "token"); !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("sign-out URL with the provider down: %v", err)
	}
	var ce *client.Error
	if err := e.app.lastFailure(t); !errors.As(err, &ce) || ce.Code != "oidc_unavailable" || !strings.Contains(err.Error(), "can't be reached") {
		t.Errorf("failure = %v", err)
	}

	up := newEnv(t)
	up.idp.SignIn(&ana)
	get(t, browser(t, false), up.appURL+client.StartPath)
	if len(up.app.signedIn) != 1 {
		t.Fatalf("not signed in: %v", up.app.failed)
	}
}

// Signing out sends the browser to the provider with the ID token, which ends its session and comes back to the app.
func TestSignOut(t *testing.T) {
	e := newEnv(t)
	e.idp.SignIn(&ana)
	b := browser(t, false)
	get(t, b, e.appURL+client.StartPath)
	idToken := e.app.signedIn[0].IDToken

	if u, err := e.c.SignOutURL(context.Background(), ""); u != "" || err != nil {
		t.Errorf("no ID token: %q, %v", u, err)
	}
	u, err := e.c.SignOutURL(context.Background(), idToken)
	if err != nil {
		t.Fatal(err)
	}
	if at, _ := get(t, b, u); at.String() != e.appURL+"/" {
		t.Errorf("signed out to %s", at)
	}
	if out := e.idp.SignedOut(); len(out) != 1 || out[0] != idToken || e.idp.SignedIn() != nil {
		t.Errorf("provider: signed out %v, signed in %+v", out, e.idp.SignedIn())
	}
	parsed, _ := url.Parse(u)
	if q := parsed.Query(); q.Get("client_id") != clientID || q.Get("post_logout_redirect_uri") != e.appURL+"/" {
		t.Errorf("sign-out URL = %s", u)
	}

	// Signed out there, the next sign-in has to sign in again.
	get(t, b, e.appURL+client.StartPath)
	if err := e.app.lastFailure(t); !errors.Is(err, client.ErrRefused) {
		t.Errorf("signing in again: %v", err)
	}
}

// Codes lists every error the app translates.
func TestCodes(t *testing.T) {
	if len(client.Codes) != 3 {
		t.Errorf("codes = %v", client.Codes)
	}
	for _, e := range []*client.Error{client.ErrUnavailable, client.ErrExpired, client.ErrRefused} {
		if e.Error() != e.Msg || e.Code == "" {
			t.Errorf("%+v", e)
		}
	}
}

// ?prompt=login asks the provider for a fresh sign-in, which the identity's AuthTime says: an app confirms a change
// with it. Other prompts aren't passed on.
func TestSignInPromptLogin(t *testing.T) {
	e := newEnv(t)
	long := time.Now().Add(-time.Hour).Truncate(time.Second)
	e.idp.SignIn(&clienttest.User{Subject: "s", Email: "s@example.com", AuthTime: long})
	b := browser(t, false)
	get(t, b, e.appURL+client.StartPath+"?prompt=none")
	if got := e.app.signedIn[0].AuthTime; !got.Equal(long) {
		t.Errorf("a plain sign-in: auth time %v, want %v", got, long)
	}
	if at, _ := get(t, b, e.appURL+client.StartPath+"?prompt=login&next=/me"); at.Path != "/me" {
		t.Fatalf("landed on %s", at)
	}
	if got := e.app.signedIn[1].AuthTime; time.Since(got) > time.Minute {
		t.Errorf("prompt=login: auth time %v", got)
	}
}

// The fake answers with the user as they are now: a test changes them at the provider after SignIn.
func TestSignInSeesUserChanges(t *testing.T) {
	e := newEnv(t)
	u := clienttest.User{Subject: "s", Email: "s@example.com"}
	e.idp.SignIn(&u)
	u.Groups = []string{"fit:admin"}
	get(t, browser(t, false), e.appURL+client.StartPath)
	if len(e.app.signedIn) != 1 || !e.app.signedIn[0].Admin || !u.AuthTime.IsZero() {
		t.Errorf("signed in %+v, user %+v", e.app.signedIn, u)
	}
}

// With secure cookies the sign-in's cookie is __Host-: a sibling subdomain can't plant one, and the plain name is
// ignored.
func TestSecureFlowCookie(t *testing.T) {
	e := newEnv(t)
	e.idp.SignIn(&ana)
	c := client.New(client.Config{Issuer: e.idp.URL, ClientID: clientID, ClientSecret: secret, AppURL: e.appURL, SecureCookies: true}, e.app)
	start := httptest.NewRecorder()
	c.Start(start, httptest.NewRequest("GET", e.appURL+client.StartPath, nil))
	cookies := start.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-kipitid_flow" || cookies[0].Path != "/" || !cookies[0].Secure ||
		cookies[0].Domain != "" {
		t.Fatalf("cookies = %+v", cookies)
	}
	_, location := get(t, browser(t, true), start.Header().Get("Location"))
	for _, name := range []string{"kipitid_flow", "__Host-kipitid_flow"} {
		cb := httptest.NewRecorder()
		r := httptest.NewRequest("GET", location, nil)
		r.AddCookie(&http.Cookie{Name: name, Value: cookies[0].Value})
		c.Callback(cb, r)
		if signedIn := len(e.app.signedIn) == 1; signedIn != (name == "__Host-kipitid_flow") {
			t.Errorf("%s: signed in %+v, failed %v", name, e.app.signedIn, e.app.failed)
		}
	}
}
