package accountshttp_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

// holder holds the home provider's sign-ins for the link step, by a cookie, as the client module does.
type holder struct {
	mu      sync.Mutex
	held    map[string]accounts.Identity
	claimed map[string]bool
	// down makes the provider unreachable for SignOutURL.
	down bool
}

func (h *holder) key(r *http.Request) string {
	c, err := r.Cookie("link")
	if err != nil {
		return ""
	}
	return c.Value
}

func (h *holder) hold(id accounts.Identity) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.held == nil {
		h.held, h.claimed = map[string]accounts.Identity{}, map[string]bool{}
	}
	key := "k" + id.Subject
	h.held[key] = id
	return key
}

func (h *holder) Pending(r *http.Request) (accounts.Identity, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	id, ok := h.held[h.key(r)]
	return id, ok
}

func (h *holder) Claim(r *http.Request) (accounts.Identity, func(bool), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := h.key(r)
	id, ok := h.held[key]
	if !ok || h.claimed[key] {
		return accounts.Identity{}, nil, false
	}
	h.claimed[key] = true
	return id, func(done bool) {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.claimed[key] = false; done {
			delete(h.held, key)
		}
	}, true
}

func (h *holder) SignOutURL(_ context.Context, idToken string) (string, error) {
	if h.down {
		return "", errors.New("provider down")
	}
	return "https://kipitid.test/end_session?id_token_hint=" + idToken, nil
}

func (h *holder) Drop(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.held, h.key(r))
	http.SetCookie(w, &http.Cookie{Name: "link", MaxAge: -1})
}

// homeApp is an app whose home provider is kipitid: its callback (the client module's, here a route taking who the
// provider vouched for from the query) signs in through SignInHome, and holds the sign-in for the link step when an
// account made here has its email.
func homeApp(t *testing.T) (*app, *holder) {
	t.Helper()
	h := &holder{}
	a := newApp(t, config{opts: accounts.Options[user]{Home: &accounts.Provider{Name: "kipitid", Issuer: "https://kipitid.test"}},
		http: accountshttp.Options[user]{Home: h, Public: []string{"GET /api/auth/oidc/callback"}}})
	a.repo.AddProvider(accounts.Provider{Name: "kipitid", Issuer: "https://kipitid.test", Policy: accounts.ProviderHome})
	return a, h
}

func (a *app) homeCallback(t *testing.T, h *holder, sub, email string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	return a.homeSignIn(t, h, accounts.Identity{Issuer: "https://kipitid.test", Subject: sub, Email: email, Name: "Zoé", AuthTime: a.clock.Now()})
}

func (a *app) homeSignIn(t *testing.T, h *holder, id accounts.Identity) (*httptest.ResponseRecorder, string) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/auth/oidc/callback", func(w http.ResponseWriter, r *http.Request) {
		err := a.srv.SignInHome(w, r, id)
		if errors.Is(err, accounts.ErrLinkRequired) {
			http.SetCookie(w, &http.Cookie{Name: "link", Value: h.hold(id)})
			http.Redirect(w, r, "/link", http.StatusFound)
			return
		}
		if err != nil {
			http.Redirect(w, r, "/?error="+url.QueryEscape(err.Error()), http.StatusFound)
			return
		}
		http.Redirect(w, r, "/", http.StatusFound)
	})
	w := httptest.NewRecorder()
	a.srv.Protect(mux).ServeHTTP(w, httptest.NewRequest("GET", "/api/auth/oidc/callback", nil))
	link := ""
	if _, v, ok := strings.Cut(w.Header().Get("Set-Cookie"), "link="); ok {
		link, _, _ = strings.Cut(v, ";")
	}
	return w, link
}

// The home provider's first sign-in makes the account and signs it in.
func TestSignInHome(t *testing.T) {
	a, h := homeApp(t)
	res, _ := a.homeCallback(t, h, "zoe", "zoe@b.c")
	if res.Code != http.StatusFound || res.Header().Get("Location") != "/" {
		t.Fatalf("sign-in: %d %v", res.Code, res.Header())
	}
	session := sessionOf(t, res).Value
	if w := a.do(req{method: "GET", path: "/api/me", cookie: session}); !strings.Contains(w.Body.String(), `"email":"zoe@b.c"`) {
		t.Errorf("me: %s", w.Body)
	}
}

// An account made here with the provider's email is handed over by its own password, at the link step, once; a wrong
// password counts and gives the step back.
func TestHomeLinkRoutes(t *testing.T) {
	a, h := homeApp(t)
	a.setUp(t)
	want(t, "nothing held", a.do(req{method: "GET", path: accountshttp.LinkPath}), http.StatusBadRequest, "link_expired")
	res, key := a.homeCallback(t, h, "admin-sub", "admin@b.c")
	if res.Code != http.StatusFound || res.Header().Get("Location") != "/link" || key == "" {
		t.Fatalf("callback: %d %v", res.Code, res.Header())
	}
	held := map[string]string{"Cookie": "link=" + key}
	if w := a.do(req{method: "GET", path: accountshttp.LinkPath, header: held}); strings.TrimSpace(w.Body.String()) != `{"email":"admin@b.c"}` {
		t.Errorf("pending: %d %s", w.Code, w.Body)
	}
	want(t, "wrong password", a.do(req{method: "POST", path: accountshttp.LinkPath, body: `{"password":"nope"}`, header: held}),
		http.StatusUnauthorized, "invalid_credentials")
	w := a.do(req{method: "POST", path: accountshttp.LinkPath, body: `{"password":"` + pw + `"}`, header: held})
	if w.Code != http.StatusOK || cookieOf(w, "_session") == nil || !strings.Contains(w.Body.String(), `"email":"admin@b.c"`) {
		t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	want(t, "used up", a.do(req{method: "POST", path: accountshttp.LinkPath, body: `{"password":"` + pw + `"}`, header: held}),
		http.StatusBadRequest, "link_expired")
	ceremony(t, a.do(req{method: "POST", path: accountshttp.LinkPath + "/passkey/options", body: `{}`}))
	want(t, "with a passkey, nothing held", a.do(req{method: "POST", path: accountshttp.LinkPath + "/passkey", body: `{"ceremony":"x","credential":{}}`}),
		http.StatusBadRequest, "link_expired")
}

// The person chooses another account: the held sign-in goes.
func TestHomeLinkDropped(t *testing.T) {
	a, h := homeApp(t)
	a.setUp(t)
	_, key := a.homeCallback(t, h, "admin-sub", "admin@b.c")
	held := map[string]string{"Cookie": "link=" + key}
	if w := a.do(req{method: "DELETE", path: accountshttp.LinkPath, header: held}); w.Code != http.StatusNoContent {
		t.Fatalf("drop: %d %s", w.Code, w.Body)
	}
	want(t, "dropped", a.do(req{method: "GET", path: accountshttp.LinkPath, header: held}), http.StatusBadRequest, "link_expired")
}

// An account with a passkey hands itself over with it alone.
func TestHomeLinkWithPasskey(t *testing.T) {
	a, h := homeApp(t)
	admin := a.setUp(t)
	adminID := a.user(t, admin).ID
	c := ceremony(t, a.do(req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"` + pw + `"}`, cookie: admin}))
	a.do(req{method: "POST", path: "/api/me/passkeys", body: answer(c, adminID, map[string]any{"name": "Laptop"}), cookie: admin})
	_, key := a.homeCallback(t, h, "admin-sub", "admin@b.c")
	held := map[string]string{"Cookie": "link=" + key}
	c = ceremony(t, a.do(req{method: "POST", path: accountshttp.LinkPath + "/passkey/options", body: `{}`, header: held}))
	w := a.do(req{method: "POST", path: accountshttp.LinkPath + "/passkey", body: answer(c, adminID, nil), header: held})
	if w.Code != http.StatusOK || cookieOf(w, "_session") == nil {
		t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	want(t, "used up", a.do(req{method: "GET", path: accountshttp.LinkPath, header: held}), http.StatusBadRequest, "link_expired")
}

// A home admin reaches the admin routes, the module's and the app's, through the provider's second factor (Identity.MFA),
// until AdminMFAWindow after it passed; adding a second factor here is refused.
func TestHomeAdminRoutes(t *testing.T) {
	for name, c := range map[string]struct {
		mfa    bool
		later  time.Duration
		status int
		code   string
	}{
		"provider's second factor": {true, 0, http.StatusOK, ""},
		"none there":               {false, 0, http.StatusForbidden, "provider_mfa_required"},
		"window over":              {true, accounts.AdminMFAWindow, http.StatusForbidden, "reauth_required"},
	} {
		t.Run(name, func(t *testing.T) {
			a, h := homeApp(t)
			res, _ := a.homeSignIn(t, h, accounts.Identity{Issuer: "https://kipitid.test", Subject: "boss", Email: "boss@b.c",
				Admin: true, MFA: c.mfa, AuthTime: a.clock.Now()})
			session := sessionOf(t, res).Value
			a.clock.Advance(c.later)
			for _, path := range []string{"/api/admin/users", "/api/admin/stats"} {
				if w := a.do(req{method: "GET", path: path, cookie: session}); w.Code != c.status || code(w) != c.code {
					t.Errorf("%s: %d %s", path, w.Code, w.Body)
				}
			}
			want(t, "TOTP here", a.do(req{method: "POST", path: "/api/me/totp", body: `{"password":""}`, cookie: session}),
				http.StatusForbidden, "at_provider")
			want(t, "passkey here", a.do(req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":""}`, cookie: session}),
				http.StatusForbidden, "at_provider")
		})
	}
}

// Signing out a session signed in at the home provider answers where to sign out there too; any other session, or one
// whose provider can't be reached, signs out here only.
func TestHomeLogout(t *testing.T) {
	a, h := homeApp(t)
	signIn := func(sub string) string {
		res, _ := a.homeSignIn(t, h, accounts.Identity{Issuer: "https://kipitid.test", Subject: sub, Email: sub + "@b.c", IDToken: "id-" + sub,
			AuthTime: a.clock.Now()})
		return sessionOf(t, res).Value
	}
	admin := a.setUp(t) // the first account is made here, with a password
	zoe := signIn("zoe")
	w := a.do(req{method: "POST", path: "/api/auth/logout", cookie: zoe})
	if body := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK ||
		body != `{"redirect":"https://kipitid.test/end_session?id_token_hint=id-zoe"}` || sessionOf(t, w).MaxAge >= 0 {
		t.Errorf("home session: %d %s", w.Code, body)
	}
	want(t, "signed out here", a.do(req{method: "GET", path: "/api/me", cookie: zoe}), http.StatusUnauthorized, "signed_out")
	if w := a.do(req{method: "POST", path: "/api/auth/logout", cookie: zoe}); w.Code != http.StatusNoContent {
		t.Errorf("a session gone: %d %s", w.Code, w.Body)
	}
	if w := a.do(req{method: "POST", path: "/api/auth/logout", cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("a password session: %d %s", w.Code, w.Body)
	}
	bo := signIn("bo")
	h.down = true
	if w := a.do(req{method: "POST", path: "/api/auth/logout", cookie: bo}); w.Code != http.StatusNoContent {
		t.Errorf("provider down: %d %s", w.Code, w.Body)
	}
	want(t, "signed out here, provider down", a.do(req{method: "GET", path: "/api/me", cookie: bo}), http.StatusUnauthorized, "signed_out")
}

// The link step says whether the account can hand itself over with a passkey: it has one, and the app serves the
// passkey link.
func TestHomeLinkPasskeyOffered(t *testing.T) {
	for name, c := range map[string]struct {
		passkey, off bool
		want         string
	}{
		"no passkey":   {want: `{"email":"admin@b.c"}`},
		"a passkey":    {passkey: true, want: `{"email":"admin@b.c","passkey":true}`},
		"passkeys off": {passkey: true, off: true, want: `{"email":"admin@b.c"}`},
	} {
		t.Run(name, func(t *testing.T) {
			h := &holder{}
			a := newApp(t, config{opts: accounts.Options[user]{Home: &accounts.Provider{Name: "kipitid", Issuer: "https://kipitid.test"}},
				http: accountshttp.Options[user]{Home: h, PasskeysOff: c.off, Public: []string{"GET /api/auth/oidc/callback"}}})
			a.repo.AddProvider(accounts.Provider{Name: "kipitid", Issuer: "https://kipitid.test", Policy: accounts.ProviderHome})
			admin := a.setUp(t)
			if c.passkey {
				if _, err := a.repo.CreatePasskey(context.Background(), accounts.Passkey{UserID: a.user(t, admin).ID, Name: "Laptop", CredentialID: "k1"}); err != nil {
					t.Fatal(err)
				}
			}
			_, key := a.homeCallback(t, h, "admin-sub", "admin@b.c")
			w := a.do(req{method: "GET", path: accountshttp.LinkPath, header: map[string]string{"Cookie": "link=" + key}})
			if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusOK || got != c.want {
				t.Errorf("pending: %d %s", w.Code, got)
			}
		})
	}
}

// The provider's admin can't leave the app without an admin of its own: demoting or deleting the last local one is
// last_admin, as is that admin leaving.
func TestHomeAdminKeepsLocalAdmin(t *testing.T) {
	a, h := homeApp(t)
	local := a.setUp(t)
	a.enroll(t, local)
	res, _ := a.homeSignIn(t, h, accounts.Identity{Issuer: "https://kipitid.test", Subject: "boss", Email: "boss@b.c",
		Admin: true, MFA: true, AuthTime: a.clock.Now()})
	boss := sessionOf(t, res).Value
	id := a.user(t, local).ID
	want(t, "demote", a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/groups/admin", cookie: boss}), http.StatusConflict, "last_admin")
	want(t, "delete", a.do(req{method: "DELETE", path: "/api/admin/users/" + id, cookie: boss}), http.StatusConflict, "last_admin")
	want(t, "leave", a.do(req{method: "DELETE", path: "/api/me", body: `{"password":"` + pw + `"}`, cookie: local}), http.StatusConflict, "last_admin")
}
