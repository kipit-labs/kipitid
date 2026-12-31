package main

// The client module, as the apps use it, signing people in to an app through the real wire(): proof it works with
// kipitid itself, not only with its own fake provider.

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// fitApp is an app signing people in with the client module; it keeps the identities it was handed.
type fitApp struct {
	mu       sync.Mutex
	signedIn []kipitid.Identity
	failed   []error
}

// SignIn would set the app's session cookie on w.
func (a *fitApp) SignIn(_ http.ResponseWriter, _ *http.Request, id kipitid.Identity) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.signedIn = append(a.signedIn, id)
	return nil
}

func (a *fitApp) Failed(w http.ResponseWriter, _ *http.Request, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.failed = append(a.failed, err)
	http.Error(w, err.Error(), http.StatusBadRequest)
}

func (a *fitApp) last(t *testing.T) kipitid.Identity {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.failed) > 0 || len(a.signedIn) == 0 {
		t.Fatalf("signed in %+v, failed %v", a.signedIn, a.failed)
	}
	return a.signedIn[len(a.signedIn)-1]
}

// browserOf is a browser that reaches kipitid as http://kipitid.test, and apps at their own addresses.
func (a *testApp) browserOf(t *testing.T) *client {
	c := a.client(t)
	c.base = issuer
	c.http.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "kipitid.test:80" {
			addr = strings.TrimPrefix(a.url, "http://")
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	return c
}

// A member signs in to an app with the client module: sent to kipitid's sign-in page, back with their identity, an
// admin of the app by kipitid's groups once they passed a second factor (an admin signed in with a password alone is
// a member there); signing out of the app signs them out of kipitid.
func TestJourneyClient(t *testing.T) {
	fit := &fitApp{}
	var c *kipitid.Client
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+kipitid.StartPath, func(w http.ResponseWriter, r *http.Request) { c.Start(w, r) })
	mux.HandleFunc("GET "+kipitid.CallbackPath, func(w http.ResponseWriter, r *http.Request) { c.Callback(w, r) })
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "fit "+r.URL.Path) })
	appSrv := httptest.NewServer(mux)
	t.Cleanup(appSrv.Close)

	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{{ID: "fit", Secrets: []string{appSecret}, RedirectURIs: []string{appSrv.URL + kipitid.CallbackPath},
			PostLogoutRedirectURIs: []string{appSrv.URL + "/"}}}
		cfg.SecretKey = secretKey
	})
	c = kipitid.New(kipitid.Config{Issuer: issuer, ClientID: "fit", ClientSecret: appSecret, AppURL: appSrv.URL,
		HTTPClient: &http.Client{Transport: app.transport()}}, fit)
	admin := app.setUp(t) // with an authenticator app
	app.join(t, admin, "ana@kipitid.test", "Ana")
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	want(t, "make Bo admin", admin.do("PUT", "/api/admin/users/"+bo.me().ID+"/groups/admin", nil, nil), http.StatusNoContent)

	browser := func() *client { return app.browserOf(t) }
	b := browser()

	at := b.follow(appSrv.URL + kipitid.StartPath + "?next=/workouts")
	id := at.Query().Get("authRequest")
	if at.Host != "kipitid.test" || id == "" {
		t.Fatalf("signed out, sent to %s", at)
	}
	b.signIn("ana@kipitid.test")
	if at := b.follow(issuer + "/oidc/login?id=" + id); at.String() != appSrv.URL+"/workouts" {
		t.Fatalf("signed in, landed on %s", at)
	}
	me := b.me()
	ana := fit.last(t)
	if ana.Subject != me.ID || ana.Email != "ana@kipitid.test" || ana.Name != "Ana" || ana.EmailVerified || ana.Admin ||
		ana.SID != b.sessionID() {
		t.Errorf("identity = %+v", ana)
	}

	// prompt=login: kipitid asks for the password again even though Ana is signed in, and the identity says when.
	at = b.follow(appSrv.URL + kipitid.StartPath + "?prompt=login&next=/me")
	id = at.Query().Get("authRequest")
	if at.Host != "kipitid.test" || at.Query().Get("login") != "1" || id == "" {
		t.Fatalf("prompt=login, sent to %s", at)
	}
	b.signIn("ana@kipitid.test")
	if at := b.follow(issuer + "/oidc/login?id=" + id); at.String() != appSrv.URL+"/me" {
		t.Fatalf("signed in again, landed on %s", at)
	}
	if again := fit.last(t); again.Subject != ana.Subject || again.AuthTime.IsZero() || again.AuthTime.Before(ana.AuthTime) {
		t.Errorf("a fresh sign-in: auth time %v, first %v", again.AuthTime, ana.AuthTime)
	}

	// Signed in already, straight back. kipitid's admin, signed in with a second factor, is the app's.
	if at := b.follow(appSrv.URL + kipitid.StartPath); at.String() != appSrv.URL+"/" {
		t.Fatalf("signed in again, landed on %s", at)
	}
	adminBrowser := browser()
	adminBrowser.signIn("admin@kipitid.test") // password, then a recovery code
	adminBrowser.follow(appSrv.URL + kipitid.StartPath)
	if !fit.last(t).Admin {
		t.Errorf("kipitid's admin with a second factor isn't the app's: %+v", fit.last(t))
	}
	// An admin with a password alone is a member of the app.
	boBrowser := browser()
	boBrowser.signIn("bo@kipitid.test")
	boBrowser.follow(appSrv.URL + kipitid.StartPath)
	if id := fit.last(t); id.Email != "bo@kipitid.test" || id.Admin {
		t.Errorf("an admin without a second factor: %+v", id)
	}

	// Signing out of the app ends Ana's kipitid session and comes back to the app; the admin stays signed in.
	out, err := c.SignOutURL(context.Background(), ana.IDToken)
	if err != nil {
		t.Fatal(err)
	}
	if at := b.follow(out); at.String() != appSrv.URL+"/" {
		t.Errorf("signed out to %s", at)
	}
	want(t, "Ana after signing out of the app", b.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "the admin still signed in", adminBrowser.do("GET", "/api/me", nil, nil), http.StatusOK)
	if at := b.follow(appSrv.URL + kipitid.StartPath); at.Host != "kipitid.test" || at.Query().Get("authRequest") == "" {
		t.Errorf("signed out, the next sign-in went to %s", at)
	}
}
