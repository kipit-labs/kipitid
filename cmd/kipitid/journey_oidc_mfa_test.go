package main

import (
	"context"
	"database/sql"
	"net/http"
	"slices"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// An app learns how its user signed in: the ID token's amr holds the second factor (otp for a code, hwk for a
// passkey) and mfa, and acr says so. An app asking for a new sign-in (prompt=login) gets one only once the second
// step passed too.
func TestJourneyOIDCSecondFactor(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	party := app.app(t, appSecret)
	signIn := func(b *client, f flow, opts ...rp.AuthURLOpt) *oidc.IDTokenClaims {
		t.Helper()
		tokens, e := exchange(t, party, code(t, authorize(t, b, party, f, opts...), f), f)
		if e != "" {
			t.Fatal(e)
		}
		return tokens.IDTokenClaims
	}
	wantMethods := func(name string, idt *oidc.IDTokenClaims, amr ...string) {
		t.Helper()
		if !slices.Equal(idt.AuthenticationMethodsReferences, amr) || idt.AuthenticationContextClassReference != provider.ACRMFA {
			t.Errorf("%s: amr %v, acr %q", name, idt.AuthenticationMethodsReferences, idt.AuthenticationContextClassReference)
		}
	}

	b := app.browser(t)
	b.signIn("admin@kipitid.test")
	wantMethods("password and code", signIn(b, newFlow("code")), "pwd", "otp", "mfa")

	// prompt=login: the password alone is not a new sign-in, the second step is part of it.
	f := newFlow("again")
	at := authorize(t, b, party, f, rp.AuthURLOpt(rp.WithPromptURLParam("login")))
	id := at.Query().Get("authRequest")
	if at.Query().Get("login") != "1" || id == "" {
		t.Fatalf("prompt=login: sent to %s", at)
	}
	wantSecondStep(t, login(b, "admin@kipitid.test"), "totp", "recovery")
	if again := b.follow(issuer + "/oidc/login?id=" + id); again.Path == "/callback" {
		t.Fatalf("a code after the password alone: %s", again)
	}
	codes := app.recovery["admin@kipitid.test"]
	want(t, "second step", b.do("POST", "/api/auth/mfa", map[string]string{"code": codes[0]}, nil), http.StatusOK)
	tokens, e := exchange(t, party, code(t, b.follow(issuer+"/oidc/login?id="+id), f), f)
	if e != "" {
		t.Fatal(e)
	}
	wantMethods("prompt=login", tokens.IDTokenClaims, "pwd", "otp", "mfa")

	// A passkey alone.
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	key := &webauthntest.Authenticator{Origin: issuer}
	cid, cred := ceremony(t, bo, "/api/me/passkeys/options", map[string]string{"password": password}, key.Create)
	want(t, "add a passkey", bo.do("POST", "/api/me/passkeys", map[string]any{"ceremony": cid, "name": "Key", "credential": cred}, nil), http.StatusCreated)
	b2 := app.browser(t)
	cid, cred = ceremony(t, b2, "/api/auth/passkey/options", map[string]any{}, key.Get)
	want(t, "passkey", b2.do("POST", "/api/auth/passkey", map[string]any{"ceremony": cid, "credential": cred}, nil), http.StatusOK)
	wantMethods("passkey", signIn(b2, newFlow("passkey")), "hwk", "mfa")
}

// An admin's groups reach an app only from a sign-in that passed a second factor: an admin who signed in with the
// password alone, or whose session predates kipitid recording how, is a member there.
func TestJourneyOIDCAdminNeedsSecondFactor(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	party := app.app(t, appSecret)
	isAdmin := func(name string, b *client, want bool) {
		t.Helper()
		f := newFlow(name)
		tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
		if e != "" {
			t.Fatal(e)
		}
		info, err := rp.Userinfo[*oidc.UserInfo](context.Background(), tokens.AccessToken, "Bearer", tokens.IDTokenClaims.Subject, party)
		if err != nil {
			t.Fatal(err)
		}
		for what, claims := range map[string]map[string]any{"ID token": tokens.IDTokenClaims.Claims, "userinfo": info.Claims} {
			if groups, ok := claims["groups"].([]any); !ok || slices.Contains(groups, any("admin")) != want {
				t.Errorf("%s: %s groups = %#v", name, what, claims["groups"])
			}
		}
	}

	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	want(t, "make Bo admin", admin.do("PUT", "/api/admin/users/"+bo.me().ID+"/groups/admin", nil, nil), http.StatusNoContent)
	b := app.browser(t)
	b.signIn("bo@kipitid.test")
	isAdmin("password alone", b, false)
	app.enroll(t, b)
	isAdmin("after his second factor", b, true)

	// A session from before migration 00003 reads amr "pwd", whatever the account has since.
	a := app.browser(t)
	a.signIn("admin@kipitid.test")
	isAdmin("password and code", a, true)
	db, err := sql.Open("sqlite", app.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE sessions SET amr = 'pwd', mfa_at = NULL`); err != nil {
		t.Fatal(err)
	}
	isAdmin("a session from before", a, false)
}
