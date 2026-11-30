package main

// OpenID Connect attacks: each test plays one, and kipitid must turn it away.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/client/rp"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
)

// A sign-in request belongs to the browser that started it: someone else's browser, signed in, opening it gets no
// code (the attacker would have a victim sign in to the attacker's request, or the other way round).
func TestJourneyOIDCRequestBoundToBrowser(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	party := app.app(t, appSecret)
	attacker := app.browser(t)
	f := newFlow("bound")
	id := authorize(t, attacker, party, f).Query().Get("authRequest")
	if id == "" {
		t.Fatal("no request id")
	}

	victim := app.browser(t)
	victim.signIn("admin@kipitid.test")
	res, err := victim.http.Get(issuer + "/oidc/login?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || res.Header.Get("Location") != "" {
		t.Errorf("another browser opening the request: %d to %s", res.StatusCode, res.Header.Get("Location"))
	}

	attacker.signIn("admin@kipitid.test")
	code(t, attacker.follow(issuer+"/oidc/login?id="+id), f)
}

// postToken posts a token request form from c's address, returning the status.
func (c *client) postToken(form url.Values) int {
	c.t.Helper()
	res, err := c.http.Post(issuer+"/oidc/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		c.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// Someone hammering the token endpoint is stopped after a few refusals, and fills the audit log only with
// refusals of real apps: a made-up client_id is nobody's to look into.
func TestJourneyOIDCTokenRefusals(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	b := app.browser(t)
	tries, refused := 0, 0
	for ; refused < 100; refused++ {
		form := url.Values{"grant_type": {"authorization_code"}, "code": {"guess"}, "client_id": {"ghost-" + strings.Repeat("x", refused)},
			"client_secret": {"x"}}
		if refused%2 == 0 {
			form.Set("client_id", "trek")
		}
		status := b.postToken(form)
		if status == http.StatusTooManyRequests {
			break
		}
		if status != http.StatusUnauthorized && status != http.StatusBadRequest {
			t.Fatalf("refusal %d: %d", refused, status)
		}
		tries += 1 - refused%2
	}
	if refused == 100 {
		t.Fatal("100 refusals and still going")
	}

	var events []domain.AuditEvent
	admin.do("GET", "/api/admin/audit", nil, &events)
	n := 0
	for _, e := range events {
		if e.Kind == domain.AuditTokenRefused {
			n++
			if !strings.HasPrefix(e.Detail, "trek: ") {
				t.Errorf("recorded: %q", e.Detail)
			}
		}
	}
	if n != tries {
		t.Errorf("%d refusals recorded, want trek's %d", n, tries)
	}
}

// An app that proved itself with its secret isn't stopped by codes refused for it: someone who makes the app redeem
// bogus codes (a forged sign-in cookie) can't use up the app's address's budget and block its real sign-ins.
func TestJourneyOIDCTokenBadCodes(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	party := app.app(t, appSecret)
	b := app.browser(t)
	for i := range 60 { // twice the 30 refusals an address gets
		form := url.Values{"grant_type": {"authorization_code"}, "code": {"bogus"}, "client_id": {"trek"}, "client_secret": {appSecret},
			"redirect_uri": {callback}, "code_verifier": {"v"}}
		if status := b.postToken(form); status != http.StatusBadRequest {
			t.Fatalf("bogus code %d: %d", i, status)
		}
	}
	f := newFlow("real")
	id := authorize(t, b, party, f).Query().Get("authRequest")
	b.signIn("ana@kipitid.test")
	if _, refused := exchange(t, party, code(t, b.follow(issuer+"/oidc/login?id="+id), f), f); refused != "" {
		t.Fatalf("real sign-in after bogus codes: %s", refused)
	}
}

// A code redeemed after the kipitid session that signed in ended would give the app a session of that sid which no
// later event ends: once it's signed out, revoked from the sessions list or with the others, its code gives nothing.
// Another session's code still works.
func TestJourneyOIDCCodeOfEndedSession(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	party := app.app(t, appSecret)
	keep := app.browser(t)
	keep.signIn("ana@kipitid.test")
	for name, end := range map[string]func(b *client){
		"signed out": func(b *client) { want(t, "sign out", b.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent) },
		"revoked": func(b *client) {
			want(t, "revoke", keep.do("DELETE", "/api/me/sessions/"+b.sessionID(), nil, nil), http.StatusNoContent)
		},
		"the others signed out": func(*client) {
			want(t, "sign out the others", keep.do("DELETE", "/api/me/sessions", nil, nil), http.StatusNoContent)
		},
	} {
		b := app.browser(t)
		b.signIn("ana@kipitid.test")
		f, kf := newFlow("ended"), newFlow("kept")
		ended, kept := code(t, authorize(t, b, party, f), f), code(t, authorize(t, keep, party, kf), kf)
		end(b)
		if _, e := exchange(t, party, ended, f); e != "invalid_grant" {
			t.Errorf("%s: its code gave %q", name, e)
		}
		if _, e := exchange(t, party, kept, kf); e != "" {
			t.Errorf("%s: the kept session's code: %q", name, e)
		}
	}
}

// signed is a JWT of claims signed with kipitid's current key, as kipitid would sign it.
func (a *testApp) signed(t *testing.T, claims map[string]any) string {
	t.Helper()
	st, err := sqlite.Open(context.Background(), a.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, err := newProvider(a.cfg, st, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	kid, key, err := svc.SigningKey(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: kid}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(claims)
	jws, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jws.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Only an ID token kipitid gave a configured app signs its user out of kipitid: not an access token (an API
// that was sent one could sign the user out), and an expired ID token only once the user says so.
func TestJourneyOIDCEndSessionHint(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	b := app.browser(t)
	b.signIn("admin@kipitid.test")
	party := app.app(t, appSecret)
	f := newFlow("hint")
	tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if e != "" {
		t.Fatal(e)
	}
	sub := tokens.IDTokenClaims.Subject
	end := func(hint string) *url.URL {
		return b.follow(party.GetEndSessionEndpoint() + "?" + url.Values{"id_token_hint": {hint},
			"post_logout_redirect_uri": {signedOutTo}, "state": {"bye"}}.Encode())
	}

	now := time.Now()
	for name, hint := range map[string]string{
		"the access token": tokens.AccessToken,
		"no azp":           app.signed(t, map[string]any{"iss": issuer, "sub": sub, "aud": []string{"trek"}, "exp": now.Add(time.Minute).Unix(), "iat": now.Unix()}),
		"another app's":    app.signed(t, map[string]any{"iss": issuer, "sub": sub, "aud": []string{"fit"}, "azp": "fit", "exp": now.Add(time.Minute).Unix(), "iat": now.Unix()}),
	} {
		end(hint)
		want(t, name+": still signed in", b.do("GET", "/api/me", nil, nil), http.StatusOK)
	}

	expired := app.signed(t, map[string]any{"iss": issuer, "sub": sub, "aud": []string{"trek"}, "azp": "trek",
		"exp": now.Add(-time.Hour).Unix(), "iat": now.Add(-2 * time.Hour).Unix()})
	at := end(expired)
	if at.Host != "kipitid.test" || at.Path != "/sign-out" || at.Query().Get("id_token_hint") != expired || at.Query().Get("state") != "bye" {
		t.Errorf("an expired ID token: sent to %s", at)
	}
	want(t, "an expired ID token: still signed in", b.do("GET", "/api/me", nil, nil), http.StatusOK)

	// Another site's form can't confirm.
	type confirmed struct {
		status   int
		Redirect string
	}
	confirm := func(origin string) confirmed {
		form := at.Query()
		form.Set("confirm", "1")
		req, _ := http.NewRequestWithContext(context.Background(), "POST", issuer+"/oidc/end_session", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", origin)
		res, err := b.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		r := confirmed{status: res.StatusCode}
		_ = json.NewDecoder(res.Body).Decode(&r)
		return r
	}
	if r := confirm("http://evil.test"); r.status == http.StatusOK && r.Redirect != "" {
		t.Errorf("confirmed from another site: %+v", r)
	}
	want(t, "confirmed from another site: still signed in", b.do("GET", "/api/me", nil, nil), http.StatusOK)
	if r := confirm(issuer); r.status != http.StatusOK || r.Redirect != signedOutTo+"?state=bye" {
		t.Errorf("confirmed: %+v", r)
	}
	want(t, "confirmed: signed out", b.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
}

// An app asking for a fresh sign-in gets one: prompt=login and an exceeded max_age send a signed-in person to the
// sign-in form again, and prompt=none never shows kipitid's pages, answering login_required instead.
func TestJourneyOIDCPromptMaxAge(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	party := app.app(t, appSecret)
	b := app.browser(t)
	f := newFlow("prompt")
	none := rp.AuthURLOpt(rp.WithPromptURLParam("none"))

	loginRequired := func(name string, at *url.URL) {
		t.Helper()
		if q := at.Query(); at.Path != "/callback" || q.Get("error") != "login_required" || q.Get("state") != f.state || q.Get("iss") != issuer {
			t.Errorf("%s: sent to %s", name, at)
		}
	}
	loginRequired("prompt=none, signed out", authorize(t, b, party, f, none))

	b.signIn("admin@kipitid.test")
	code(t, authorize(t, b, party, f, none), f)
	loginRequired("prompt=none, past max_age", authorize(t, b, party, f, none, rp.AuthURLOpt(rp.WithURLParam("max_age", "0"))))
	code(t, authorize(t, b, party, f, rp.AuthURLOpt(rp.WithURLParam("max_age", "3600"))), f)

	before := time.Now().Truncate(time.Second)
	at := authorize(t, b, party, f, rp.AuthURLOpt(rp.WithPromptURLParam("login")))
	id := at.Query().Get("authRequest")
	if at.Host != "kipitid.test" || at.Path != "/" || id == "" || at.Query().Get("login") != "1" {
		t.Fatalf("prompt=login, signed in: sent to %s", at)
	}
	if again := b.follow(issuer + "/oidc/login?id=" + id); again.Path == "/callback" {
		t.Fatalf("prompt=login: a code without signing in again: %s", again)
	}
	b.signIn("admin@kipitid.test")
	tokens, e := exchange(t, party, code(t, b.follow(issuer+"/oidc/login?id="+id), f), f)
	if e != "" {
		t.Fatal(e)
	}
	if auth := tokens.IDTokenClaims.GetAuthTime(); auth.Before(before) {
		t.Errorf("auth_time %s, before the request at %s", auth, before)
	}
}

// An access token is a JWT op types "JWT", not "at+jwt" (RFC 9068), so an API tells it from an ID token by its
// client_id claim, which ID tokens also carry; ID tokens alone have a nonce and azp.
func TestJourneyOIDCAccessTokenClaims(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	b := app.browser(t)
	b.signIn("admin@kipitid.test")
	party := app.app(t, appSecret)
	f := newFlow("at")
	tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if e != "" {
		t.Fatal(e)
	}
	claims := func(jwt string) map[string]any {
		parts := strings.Split(jwt, ".")
		raw, err := base64.RawURLEncoding.DecodeString(parts[1])
		var c map[string]any
		if err != nil || len(parts) != 3 || json.Unmarshal(raw, &c) != nil {
			t.Fatalf("JWT %q", jwt)
		}
		return c
	}
	at, idt := claims(tokens.AccessToken), claims(tokens.IDToken)
	if at["client_id"] != "trek" || at["iss"] != issuer || at["azp"] != nil || at["nonce"] != nil {
		t.Errorf("access token claims = %v", at)
	}
	if idt["azp"] != "trek" || idt["nonce"] != f.nonce {
		t.Errorf("ID token claims = %v", idt)
	}
}
