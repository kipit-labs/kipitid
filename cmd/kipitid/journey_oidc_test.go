package main

// OpenID Connect journeys: a real relying party (zitadel's rp) signs people in to an app through the real wire(),
// the way kipitrek and kipitfit will.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

const (
	issuer      = "http://kipitid.test"
	appSecret   = "trek-secret-0123456789abcdef0123456789"
	oldSecret   = "trek-secret-old-0123456789abcdef012345"
	callback    = "http://localhost/callback"
	signedOutTo = "http://localhost/signed-out"
)

var secretKey = age.NewIdentity()

func withClients(c *config.Config) {
	c.Clients = []domain.OIDCClient{{ID: "trek", Secrets: []string{appSecret, oldSecret}, RedirectURIs: []string{callback},
		PostLogoutRedirectURIs: []string{signedOutTo}}}
	c.SecretKey = secretKey
}

// browser is a client on kipitid's own URL that follows kipitid's redirects and stops at the app's.
func (a *testApp) browser(t *testing.T) *client {
	c := a.client(t)
	c.base = issuer
	c.http.CheckRedirect = func(req *http.Request, _ []*http.Request) error {
		if req.URL.Host != "kipitid.test" {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return c
}

// signIn signs the browser in with a password, as the sign-in page does, then with a recovery code when the account
// has an authenticator app (a recovery code, unlike an app code, needs no move of the clock).
func (c *client) signIn(email string) {
	c.t.Helper()
	r := c.do("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil)
	if codes := c.app.recovery[email]; r.status == http.StatusAccepted && len(codes) > 0 {
		c.app.recovery[email] = codes[1:]
		r = c.do("POST", "/api/auth/mfa", map[string]string{"code": codes[0]}, nil)
	}
	want(c.t, "sign in", r, http.StatusOK)
}

type nonceKey struct{}

// allScopes is what a kipit app asks for; an app of any other kind asks for the standard ones only.
var allScopes = []string{"openid", "profile", "email", "groups", "kipit"}

// app is the relying party: trek, with secret, asking for scopes (allScopes when none).
func (a *testApp) app(t *testing.T, secret string, scopes ...string) rp.RelyingParty {
	t.Helper()
	return a.appAs(t, "trek", secret, scopes...)
}

// appAs is the relying party of client id.
func (a *testApp) appAs(t *testing.T, id, secret string, scopes ...string) rp.RelyingParty {
	t.Helper()
	if scopes == nil {
		scopes = allScopes
	}
	party, err := rp.NewRelyingPartyOIDC(context.Background(), issuer, id, secret, callback, scopes,
		rp.WithHTTPClient(&http.Client{Transport: a.transport()}),
		rp.WithVerifierOpts(rp.WithNonce(func(ctx context.Context) string { n, _ := ctx.Value(nonceKey{}).(string); return n })))
	if err != nil {
		t.Fatal(err)
	}
	return party
}

// flow is one sign-in: its PKCE verifier, state and nonce.
type flow struct{ verifier, state, nonce string }

func newFlow(name string) flow {
	return flow{"verifier-" + name + "-0123456789abcdefghijklmnop", "state-" + name, "nonce-" + name}
}

func (f flow) ctx() context.Context {
	return context.WithValue(context.Background(), nonceKey{}, f.nonce)
}

// authorize sends the browser to kipitid for party and returns where kipitid sent it last: the app's callback, or
// a kipitid page.
func authorize(t *testing.T, b *client, party rp.RelyingParty, f flow, extra ...rp.AuthURLOpt) *url.URL {
	t.Helper()
	opts := append([]rp.AuthURLOpt{rp.WithCodeChallenge(oidc.NewSHACodeChallenge(f.verifier)),
		rp.AuthURLOpt(rp.WithURLParam("nonce", f.nonce))}, extra...)
	return b.follow(rp.AuthURL(f.state, party, opts...))
}

// follow GETs u, following kipitid's redirects, and returns the URL it ended at (the last Location for the app's).
func (c *client) follow(u string) *url.URL {
	c.t.Helper()
	res, err := c.http.Get(u)
	if err != nil {
		c.t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if loc, err := res.Location(); err == nil {
		return loc
	}
	return res.Request.URL
}

// code is the code of the app's callback, checked against the flow and kipitid's issuer (RFC 9207).
func code(t *testing.T, at *url.URL, f flow) string {
	t.Helper()
	q := at.Query()
	if at.Host != "localhost" || at.Path != "/callback" || q.Get("state") != f.state || q.Get("iss") != issuer || q.Get("code") == "" {
		t.Fatalf("callback = %s", at)
	}
	return q.Get("code")
}

// An app signs a member in: sent to the sign-in page when signed out, back with a code once signed in, straight
// back when already signed in, with no consent screen. The tokens say who they are, and signing out of the app
// signs out of kipitid.
func TestJourneyOIDC(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	party := app.app(t, appSecret)
	b := app.browser(t)

	f := newFlow("first")
	at := authorize(t, b, party, f)
	id := at.Query().Get("authRequest")
	if at.Host != "kipitid.test" || at.Path != "/" || id == "" {
		t.Fatalf("signed out, sent to %s", at)
	}
	b.signIn("ana@kipitid.test")
	tokens, err := rp.CodeExchange[*oidc.IDTokenClaims](f.ctx(), code(t, b.follow(issuer+"/oidc/login?id="+id), f), party,
		rp.WithCodeVerifier(f.verifier))
	if err != nil {
		t.Fatal(err)
	}
	me := b.me()
	idt := tokens.IDTokenClaims
	if idt.Subject != me.ID || idt.Email != "ana@kipitid.test" || idt.Name != "Ana" || idt.Nonce != f.nonce ||
		!slices.Equal(idt.AuthenticationMethodsReferences, []string{"pwd"}) || idt.AuthenticationContextClassReference != provider.ACRPassword || idt.AuthTime == 0 ||
		idt.Claims["email_verified"] != false || idt.Claims["kipitid_unit"] != "kg" || idt.SessionID != b.sessionID() {
		t.Errorf("ID token = %+v", idt)
	}
	if groups, _ := idt.Claims["groups"].([]any); groups == nil || len(groups) != 0 {
		t.Errorf("groups = %#v", idt.Claims["groups"])
	}
	info, err := rp.Userinfo[*oidc.UserInfo](context.Background(), tokens.AccessToken, "Bearer", me.ID, party)
	if err != nil || info.Subject != me.ID || info.Email != "ana@kipitid.test" || info.Name != "Ana" || info.Claims["email_verified"] != false {
		t.Errorf("userinfo = %+v, %v", info, err)
	}
	if tokens.RefreshToken != "" {
		t.Error("a refresh token was issued")
	}

	// Signed in already: straight back, the admin's groups in the token, the old secret still good during a rotation.
	b2 := app.browser(t)
	b2.signIn("admin@kipitid.test")
	f = newFlow("again")
	tokens, err = rp.CodeExchange[*oidc.IDTokenClaims](f.ctx(), code(t, authorize(t, b2, party, f), f), app.app(t, oldSecret),
		rp.WithCodeVerifier(f.verifier))
	if err != nil {
		t.Fatal(err)
	}
	if groups, _ := tokens.IDTokenClaims.Claims["groups"].([]any); len(groups) != 1 || groups[0] != "admin" {
		t.Errorf("admin groups = %#v", tokens.IDTokenClaims.Claims["groups"])
	}
	if sid := tokens.IDTokenClaims.SessionID; sid != b2.sessionID() || sid == idt.SessionID {
		t.Errorf("sid = %q, Ana's %q", sid, idt.SessionID)
	}

	// Signing out of the app needs its ID token: a bare link signs nobody out.
	b2.follow(issuer + "/oidc/end_session?post_logout_redirect_uri=" + url.QueryEscape(signedOutTo) + "&client_id=trek")
	want(t, "after a bare sign-out link", b2.do("GET", "/api/me", nil, nil), http.StatusOK)
	end := party.GetEndSessionEndpoint() + "?" + url.Values{"id_token_hint": {tokens.IDToken},
		"post_logout_redirect_uri": {signedOutTo}, "state": {"bye"}}.Encode()
	if at := b2.follow(end); at.String() != signedOutTo+"?state=bye" {
		t.Errorf("signed out to %s", at)
	}
	want(t, "after signing out of the app", b2.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "Ana still signed in", b.do("GET", "/api/me", nil, nil), http.StatusOK)

	var events []domain.AuditEvent
	admin.do("GET", "/api/admin/audit", nil, &events)
	if !slices.ContainsFunc(events, func(e domain.AuditEvent) bool {
		return e.Kind == domain.AuditAppSignedOut && e.Email == "admin@kipitid.test" && e.Detail == "trek"
	}) {
		t.Errorf("no sign-out in the audit log: %+v", events)
	}
}

// exchange swaps a code for tokens and returns the OAuth error ("" when it worked).
func exchange(t *testing.T, party rp.RelyingParty, code string, f flow) (*oidc.Tokens[*oidc.IDTokenClaims], string) {
	t.Helper()
	tokens, err := rp.CodeExchange[*oidc.IDTokenClaims](f.ctx(), code, party, rp.WithCodeVerifier(f.verifier))
	if err == nil {
		return tokens, ""
	}
	for _, e := range []string{"invalid_grant", "invalid_client", "invalid_request"} {
		if strings.Contains(err.Error(), e) {
			return nil, e
		}
	}
	t.Fatalf("exchange: %v", err)
	return nil, ""
}

// Codes go only to registered redirect URIs, need PKCE S256, the app's secret and verifier, and work once; a
// banned user's never do. Every refused exchange is in the audit log.
func TestJourneyOIDCRefused(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	party := app.app(t, appSecret)
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	f := newFlow("refused")

	evil := strings.Replace(rp.AuthURL(f.state, party, rp.WithCodeChallenge(oidc.NewSHACodeChallenge(f.verifier))),
		url.QueryEscape(callback), url.QueryEscape("http://localhost/evil"), 1)
	if at := b.follow(evil); at.Host != "kipitid.test" {
		t.Errorf("an unregistered redirect URI got %s", at)
	}
	for name, auth := range map[string]string{
		"no PKCE":   rp.AuthURL(f.state, party),
		"plain":     rp.AuthURL(f.state, party, rp.AuthURLOpt(rp.WithURLParam("code_challenge", f.verifier)), rp.AuthURLOpt(rp.WithURLParam("code_challenge_method", "plain"))),
		"form post": rp.AuthURL(f.state, party, rp.WithCodeChallenge(oidc.NewSHACodeChallenge(f.verifier)), rp.AuthURLOpt(rp.WithResponseModeURLParam(oidc.ResponseModeFormPost))),
	} {
		at := b.follow(auth)
		if q := at.Query(); at.Path != "/callback" || q.Get("error") == "" || q.Get("code") != "" || q.Get("iss") != issuer {
			t.Errorf("%s: sent to %s", name, at)
		}
	}

	implicit := strings.Replace(rp.AuthURL(f.state, party, rp.WithCodeChallenge(oidc.NewSHACodeChallenge(f.verifier))),
		"response_type=code", "response_type=id_token", 1)
	if at := b.follow(implicit); at.Host != "kipitid.test" {
		t.Errorf("implicit flow: sent to %s", at)
	}

	c := code(t, authorize(t, b, party, f), f)
	if _, e := exchange(t, app.app(t, "trek-secret-wrong-0123456789abcdef0123"), c, f); e == "" {
		t.Error("wrong secret: tokens")
	}
	if _, e := exchange(t, party, c, f); e != "invalid_grant" {
		t.Errorf("a code tried with a wrong secret still works: %q", e)
	}
	c = code(t, authorize(t, b, party, f), f)
	if _, e := exchange(t, party, c, newFlow("other")); e != "invalid_grant" {
		t.Errorf("wrong verifier: %q", e)
	}
	c = code(t, authorize(t, b, party, f), f)
	if _, e := exchange(t, party, c, f); e != "" {
		t.Fatalf("exchange: %q", e)
	}
	if _, e := exchange(t, party, c, f); e != "invalid_grant" {
		t.Errorf("replayed code: %q", e)
	}

	// Banned between the sign-in and the exchange: no tokens; after, no sign-in.
	c = code(t, authorize(t, b, party, f), f)
	var users []user
	admin.do("GET", "/api/admin/users", nil, &users)
	ana := users[slices.IndexFunc(users, func(u user) bool { return u.Email == "ana@kipitid.test" })]
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+ana.ID+"/ban", map[string]string{"reason": "spam"}, nil), http.StatusNoContent)
	if _, e := exchange(t, party, c, f); e != "invalid_grant" {
		t.Errorf("banned user's code: %q", e)
	}
	if at := authorize(t, b, party, f); at.Host != "kipitid.test" || at.Query().Get("authRequest") == "" {
		t.Errorf("banned user sent to %s", at)
	}

	var events []domain.AuditEvent
	admin.do("GET", "/api/admin/audit", nil, &events)
	refused := map[string]int{}
	for _, e := range events {
		if e.Kind == domain.AuditTokenRefused {
			refused[e.Detail]++
		}
	}
	// The client library tries the secret in the header, then in the body: some refusals come twice.
	if refused["trek: invalid_client"] != 1 || refused["trek: invalid_grant"] < 4 {
		t.Errorf("refusals in the audit log = %v", refused)
	}
}

// An app asking for the standard scopes only, as any OIDC app would, learns nothing kipit-specific: no unit,
// no groups.
func TestJourneyOIDCStandardScopes(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	b := app.browser(t)
	b.signIn("admin@kipitid.test")
	party := app.app(t, appSecret, "openid", "profile", "email")
	f := newFlow("standard")
	tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if e != "" {
		t.Fatal(e)
	}
	info, err := rp.Userinfo[*oidc.UserInfo](context.Background(), tokens.AccessToken, "Bearer", tokens.IDTokenClaims.Subject, party)
	if err != nil {
		t.Fatal(err)
	}
	for what, claims := range map[string]map[string]any{"ID token": tokens.IDTokenClaims.Claims, "userinfo": info.Claims} {
		for _, k := range []string{"kipitid_unit", "groups"} {
			if _, ok := claims[k]; ok {
				t.Errorf("%s has %s without its scope: %v", what, k, claims)
			}
		}
	}
	if tokens.IDTokenClaims.Name != "Admin" || info.Email != "admin@kipitid.test" {
		t.Errorf("standard claims lost: %+v, %+v", tokens.IDTokenClaims, info)
	}
	var doc struct {
		ScopesSupported []string `json:"scopes_supported"`
	}
	b.do("GET", "/.well-known/openid-configuration", nil, &doc)
	if !slices.Equal(doc.ScopesSupported, append(slices.Clone(allScopes), "offline_access")) {
		t.Errorf("scopes_supported = %v", doc.ScopesSupported)
	}
}

// op logs every refused request on slog's default logger.
func init() { slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) }

// Discovery says what kipitid does; a rotated key signs at once, the old one stays published, and an app's
// session from before the rotation can still sign out.
func TestJourneyOIDCKeys(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	b := app.browser(t)
	b.signIn("admin@kipitid.test")

	var doc map[string]any
	want(t, "discovery", b.do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	for k, v := range map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/oidc/authorize",
		"token_endpoint": issuer + "/oidc/token", "userinfo_endpoint": issuer + "/oidc/userinfo",
		"end_session_endpoint": issuer + "/oidc/end_session", "jwks_uri": issuer + "/oidc/keys",
		"authorization_response_iss_parameter_supported": true, "kipitid_changes_endpoint": issuer + "/api/v1/changes",
		"revocation_endpoint": issuer + "/oidc/revoke"} {
		if doc[k] != v {
			t.Errorf("discovery %s = %v, want %v", k, doc[k], v)
		}
	}
	for k, v := range map[string]string{"response_types_supported": "[code]", "grant_types_supported": "[authorization_code refresh_token]",
		"code_challenge_methods_supported": "[S256]", "id_token_signing_alg_values_supported": "[RS256]"} {
		if got := fmt.Sprint(doc[k]); got != v {
			t.Errorf("discovery %s = %s, want %s", k, got, v)
		}
	}
	for _, k := range []string{"introspection_endpoint", "device_authorization_endpoint"} {
		if _, ok := doc[k]; ok {
			t.Errorf("discovery offers %s", k)
		}
	}

	keys := func() []string {
		var set struct {
			Keys []struct{ Kid, Alg, Use string }
		}
		want(t, "keys", b.do("GET", "/oidc/keys", nil, &set), http.StatusOK)
		var ids []string
		for _, k := range set.Keys {
			if k.Alg != "RS256" || k.Use != "sig" {
				t.Errorf("key = %+v", k)
			}
			ids = append(ids, k.Kid)
		}
		return ids
	}
	before := keys()
	party := app.app(t, appSecret)
	f := newFlow("keys")
	old, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if len(before) != 1 || e != "" {
		t.Fatalf("keys = %v, %q", before, e)
	}

	if err := rotateKey(context.Background(), app.cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	after := keys()
	if len(after) != 2 || after[1] != before[0] {
		t.Fatalf("keys after the rotation = %v", after)
	}
	tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if e != "" {
		t.Fatalf("exchange after the rotation: %q", e)
	}
	if kid := tokenKeyID(t, tokens.IDToken); kid != after[0] {
		t.Errorf("signed with %s, want the new %s", kid, after[0])
	}

	end := party.GetEndSessionEndpoint() + "?" + url.Values{"id_token_hint": {old.IDToken}, "post_logout_redirect_uri": {signedOutTo}}.Encode()
	if at := b.follow(end); at.String() != signedOutTo {
		t.Errorf("signed out to %s", at)
	}
	want(t, "signed out with an ID token of the old key", b.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
}

// tokenKeyID is the kid in a JWT's header.
func tokenKeyID(t *testing.T, jwt string) string {
	t.Helper()
	head, _, _ := strings.Cut(jwt, ".")
	raw, err := base64.RawURLEncoding.DecodeString(head)
	var h struct{ Kid string }
	if err != nil || json.Unmarshal(raw, &h) != nil {
		t.Fatalf("JWT header %q", head)
	}
	return h.Kid
}
