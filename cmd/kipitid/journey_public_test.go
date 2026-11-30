package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

func withPublicClient(c *config.Config) {
	withClients(c)
	c.Clients = append(c.Clients, domain.OIDCClient{ID: "photos", Profile: "oidc", Public: true, SkipConsent: true,
		RedirectURIs: []string{"com.example.photos:/cb", "http://127.0.0.1/cb"}})
}

// publicAuthorize sends the browser to kipitid for the public app photos, back to redirect.
func publicAuthorize(b *client, redirect string, f flow, scope ...string) *url.URL {
	q := url.Values{"client_id": {"photos"}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {strings.Join(append([]string{"openid", "profile"}, scope...), " ")},
		"state": {f.state}, "nonce": {f.nonce}, "code_challenge": {oidc.NewSHACodeChallenge(f.verifier)}, "code_challenge_method": {"S256"}}
	return b.follow(issuer + "/oidc/authorize?" + q.Encode())
}

// token posts form to the token endpoint, no client secret; it returns the ID token, or the error code.
func (a *testApp) token(t *testing.T, form url.Values) (idToken, errCode string) {
	t.Helper()
	body := a.tokenBody(t, form)
	return body.IDToken, body.Error
}

type tokenBody struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	Error        string `json:"error"`
}

func (a *testApp) tokenBody(t *testing.T, form url.Values) tokenBody {
	t.Helper()
	req, _ := http.NewRequest("POST", issuer+"/oidc/token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := (&http.Client{Transport: a.transport()}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body tokenBody
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

// A public app (a phone's, or a browser's) signs people in with no secret, PKCE its only proof: back to its own
// scheme, or to a loopback address on whatever port it listens on. Without the verifier, or at a redirect it didn't
// register, it gets nothing, and a confidential app can't leave its secret out. Admins make one in the panel, with no
// secret to show or rotate.
func TestJourneyPublicClient(t *testing.T) {
	app := newTestApp(t, withPublicClient)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	b := app.browser(t)
	b.signIn("ana@kipitid.test")

	var discovery struct {
		Methods []string `json:"token_endpoint_auth_methods_supported"`
	}
	b.do("GET", "/.well-known/openid-configuration", nil, &discovery)
	if !slices.Contains(discovery.Methods, "none") {
		t.Errorf("discovery's auth methods %v", discovery.Methods)
	}

	for _, redirect := range []string{"com.example.photos:/cb", "http://127.0.0.1:53117/cb"} {
		f := newFlow("public")
		at := publicAuthorize(b, redirect, f)
		got := *at
		got.RawQuery = ""
		if got.String() != redirect || at.Query().Get("state") != f.state || at.Query().Get("code") == "" {
			t.Fatalf("%s: back at %s", redirect, at)
		}
		form := url.Values{"grant_type": {"authorization_code"}, "client_id": {"photos"}, "code": {at.Query().Get("code")}, "redirect_uri": {redirect}}
		if _, e := app.token(t, form); e == "" {
			t.Errorf("%s: a code without its verifier", redirect)
		}
		at = publicAuthorize(b, redirect, f)
		form.Set("code", at.Query().Get("code"))
		form.Set("code_verifier", f.verifier)
		if id, e := app.token(t, form); id == "" || e != "" {
			t.Errorf("%s: the exchange: %q", redirect, e)
		}
	}
	for _, redirect := range []string{"com.example.evil:/cb", "http://127.0.0.1:53117/elsewhere"} {
		if at := publicAuthorize(b, redirect, newFlow("elsewhere")); at.Host != "kipitid.test" || at.Query().Get("code") != "" {
			t.Errorf("an unregistered %s: sent to %s", redirect, at)
		}
	}

	// A phone's app stays connected the same way, with its client_id alone.
	off := newFlow("offline")
	at := publicAuthorize(b, "com.example.photos:/cb", off, "offline_access")
	got := app.tokenBody(t, url.Values{"grant_type": {"authorization_code"}, "client_id": {"photos"}, "code": {at.Query().Get("code")},
		"redirect_uri": {"com.example.photos:/cb"}, "code_verifier": {off.verifier}})
	if got.RefreshToken == "" {
		t.Fatalf("no refresh token: %+v", got)
	}
	if next := app.tokenBody(t, url.Values{"grant_type": {"refresh_token"}, "client_id": {"photos"}, "refresh_token": {got.RefreshToken}}); next.IDToken == "" ||
		next.RefreshToken == "" {
		t.Errorf("refreshed: %+v", next)
	}

	f := newFlow("trek")
	trek := app.app(t, appSecret, "openid")
	c := code(t, authorize(t, b, trek, f), f)
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {"trek"}, "code": {c}, "redirect_uri": {callback}, "code_verifier": {f.verifier}}
	if _, e := app.token(t, form); e == "" {
		t.Error("a confidential app without its secret")
	}

	var made struct {
		Client struct{ Public bool }
		Secret string
	}
	settings := map[string]any{"name": "Notes", "redirectURIs": []string{"org.example.notes:/cb"}, "public": true}
	want(t, "add a public app", admin.do("POST", "/api/admin/clients", withID("notes", settings), &made), http.StatusCreated)
	if !made.Client.Public || made.Secret != "" {
		t.Fatalf("made %+v", made)
	}
	want(t, "rotate a public app", admin.do("POST", "/api/admin/clients/notes/secret", map[string]any{}, nil), http.StatusBadRequest, "public_client")
	settings["public"] = false
	want(t, "its own scheme, not public", admin.do("POST", "/api/admin/clients", withID("jots", settings), nil), http.StatusBadRequest, "invalid_redirect")
}
