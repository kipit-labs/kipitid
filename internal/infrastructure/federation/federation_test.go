package federation

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

var ctx = context.Background()

const redirect = "http://kipitid.test/api/auth/external/callback"

func setUp(t *testing.T) (*Federation, *clienttest.Provider, domain.ExternalProvider) {
	t.Helper()
	idp := clienttest.New(t, "kipitid", "idp-secret")
	idp.SignIn(&clienttest.User{Subject: "s1", Email: "ana@idp.test", EmailVerified: true, Name: "Ana",
		Username: "Ana.B", AuthTime: time.Now().Add(-time.Hour).Truncate(time.Second)})
	return New(nil), idp, domain.ExternalProvider{Name: "IdP", Issuer: idp.URL, ClientID: "kipitid"}
}

func newFlow(fresh bool) domain.ExternalFlow {
	return domain.ExternalFlow{State: "state", Nonce: "nonce", Verifier: "verifier-0123456789012345678901234567890123456789",
		RedirectURL: redirect, Fresh: fresh}
}

// authorize sends the browser to the provider and returns the response it comes back with.
func authorize(t *testing.T, f *Federation, p domain.ExternalProvider, fl domain.ExternalFlow) url.Values {
	t.Helper()
	to, err := f.AuthURL(ctx, p, fl)
	if err != nil {
		t.Fatal(err)
	}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := browser.Get(to)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil || res.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	return back.Query()
}

func TestSignIn(t *testing.T) {
	f, idp, p := setUp(t)
	if err := f.Discover(ctx, idp.URL); err != nil {
		t.Fatal(err)
	}
	to, err := f.AuthURL(ctx, p, newFlow(false))
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(to)
	for k, v := range map[string]string{"client_id": "kipitid", "redirect_uri": redirect, "state": "state", "nonce": "nonce",
		"code_challenge_method": "S256", "scope": "openid email profile", "response_type": "code"} {
		if got := q.Query().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if q.Query().Has("prompt") || q.Query().Has("max_age") {
		t.Errorf("a sign-in asks for fresh credentials: %s", to)
	}

	c, err := f.Finish(ctx, p, "idp-secret", newFlow(false), authorize(t, f, p, newFlow(false)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Subject != "s1" || c.Email != "ana@idp.test" || !c.EmailVerified || c.Name != "Ana" ||
		c.Username != "Ana.B" || !c.AuthTime.Equal(idp.SignedIn().AuthTime) {
		t.Fatalf("claims %+v", c)
	}
}

// A fresh sign-in asks the provider for the credentials again, which makes it say when they were given.
func TestFresh(t *testing.T) {
	f, _, p := setUp(t)
	to, err := f.AuthURL(ctx, p, newFlow(true))
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(to)
	if q.Query().Get("prompt") != "login" || q.Query().Get("max_age") != "0" {
		t.Fatalf("fresh: %s", to)
	}
	c, err := f.Finish(ctx, p, "idp-secret", newFlow(true), authorize(t, f, p, newFlow(true)))
	if err != nil || time.Since(c.AuthTime) > time.Minute {
		t.Fatalf("claims %+v, %v", c, err)
	}
}

func TestRefused(t *testing.T) {
	f, idp, p := setUp(t)
	for _, tc := range []struct {
		name   string
		secret string
		change func(url.Values)
		tamper func(map[string]any)
	}{
		{name: "another issuer (mix-up)", change: func(v url.Values) { v.Set("iss", "https://evil.test") }},
		{name: "no issuer, which this provider always sends", change: func(v url.Values) { v.Del("iss") }},
		{name: "an error", change: func(v url.Values) { v.Del("code"); v.Set("error", "access_denied") }},
		{name: "a wrong code", change: func(v url.Values) { v.Set("code", "nope") }},
		{name: "a wrong secret", secret: "wrong"},
		{name: "another sign-in's ID token", tamper: func(c map[string]any) { c["nonce"] = "other" }},
		{name: "an ID token for another client", tamper: func(c map[string]any) { c["aud"] = "other" }},
		{name: "an expired ID token", tamper: func(c map[string]any) { c["exp"] = time.Now().Add(-time.Minute).Unix() }},
		{name: "no ID token", tamper: func(c map[string]any) { delete(c, "sub") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idp.Tamper(tc.tamper)
			defer idp.Tamper(nil)
			resp := authorize(t, f, p, newFlow(false))
			if tc.change != nil {
				tc.change(resp)
			}
			secret := "idp-secret"
			if tc.secret != "" {
				secret = tc.secret
			}
			if _, err := f.Finish(ctx, p, secret, newFlow(false), resp); !errors.Is(err, domain.ErrProviderRefused) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestUnreachable(t *testing.T) {
	f := New(&http.Client{Timeout: time.Second})
	is := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, domain.ErrProviderDown) {
			t.Fatalf("%s: err = %v", what, err)
		}
	}
	is("discover", f.Discover(ctx, "http://127.0.0.1:1"))
	p := domain.ExternalProvider{Issuer: "http://127.0.0.1:1", ClientID: "c"}
	_, err := f.AuthURL(ctx, p, newFlow(false))
	is("auth URL", err)
	_, err = f.Finish(ctx, p, "s", newFlow(false), url.Values{"code": {"c"}})
	is("finish", err)
}

// An email is verified only when the provider says so, as a boolean or the string some send.
func TestEmailVerified(t *testing.T) {
	f, idp, p := setUp(t)
	for v, want := range map[any]bool{true: true, "true": true, false: false, "false": false, nil: false, 1: false} {
		idp.Tamper(func(c map[string]any) {
			if c["email_verified"] = v; v == nil {
				delete(c, "email_verified")
			}
		})
		c, err := f.Finish(ctx, p, "idp-secret", newFlow(false), authorize(t, f, p, newFlow(false)))
		if err != nil || c.EmailVerified != want {
			t.Errorf("email_verified %v: %+v, %v", v, c, err)
		}
	}
}

// An admin's issuer is fetched from the server: its discovery may not send kipitid elsewhere, by a redirect to
// another host or by endpoints off HTTPS (or off the loopback, for a loopback issuer). It may move on its own host.
func TestDiscoveryStaysPut(t *testing.T) {
	var issuer string
	meta := func(w http.ResponseWriter, extra map[string]string) {
		m := map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
			"id_token_signing_alg_values_supported": []string{"RS256"}}
		for k, v := range extra {
			m[k] = v
		}
		_ = json.NewEncoder(w).Encode(m)
	}
	// Another host (an internal service, say) answering for the issuer: followed, it would pass go-oidc's checks.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { meta(w, nil) }))
	t.Cleanup(other.Close)
	for _, tc := range []struct {
		name string
		meta map[string]string
		ok   bool
	}{
		{"a well-behaved one", nil, true},
		{"endpoints over HTTPS", map[string]string{"token_endpoint": "https://idp.example/token"}, true},
		{"a move on its own host", map[string]string{"redirect": ""}, true},
		{"an authorization endpoint not over HTTP", map[string]string{"authorization_endpoint": "javascript:alert(1)"}, false},
		{"a token endpoint off HTTPS", map[string]string{"token_endpoint": "http://metadata.internal/token"}, false},
		{"keys from a file", map[string]string{"jwks_uri": "file:///etc/passwd"}, false},
		{"a redirect to another host", map[string]string{"redirect": strings.Replace(other.URL, "127.0.0.1", "localhost", 1)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if to, ok := tc.meta["redirect"]; ok && !strings.HasPrefix(r.URL.Path, "/moved") {
					http.Redirect(w, r, to+"/moved"+r.URL.Path, http.StatusFound)
					return
				}
				meta(w, tc.meta)
			}))
			t.Cleanup(srv.Close)
			issuer = srv.URL
			err := New(nil).Discover(ctx, srv.URL)
			if tc.ok != (err == nil) || err != nil && !errors.Is(err, domain.ErrProviderDown) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
