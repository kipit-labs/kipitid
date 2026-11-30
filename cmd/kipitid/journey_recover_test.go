package main

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"

	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
)

// Bo lost the phone holding his passkey. *Forgot your password?* emails him the reset link, which adds a passkey
// instead once he gives a recovery code: the new one signs him in, and every other session is out.
func TestJourneyLostPasskey(t *testing.T) {
	app := newTestApp(t, withMail)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	lost := &webauthntest.Authenticator{Origin: "http://kipitid.test"}
	id, cred := ceremony(t, bo, "/api/me/passkeys/options", map[string]string{"password": password}, lost.Create)
	var pk struct{ RecoveryCodes []string }
	want(t, "add", bo.do("POST", "/api/me/passkeys", map[string]any{"ceremony": id, "name": "Phone", "credential": cred}, &pk), http.StatusCreated)

	anon := app.client(t)
	want(t, "forgot", anon.do("POST", "/api/auth/password/forgot", map[string]string{"email": "bo@kipitid.test"}, nil), http.StatusNoContent)
	app.wait()
	token := tokenIn(t, app.lastLink(t, "bo@kipitid.test"))
	key := &webauthntest.Authenticator{Origin: "http://kipitid.test"}
	var start struct{ Code bool }
	want(t, "options", anon.do("POST", "/api/auth/recover/options", map[string]string{"token": token}, &start), http.StatusOK)
	if !start.Code {
		t.Fatal("no code asked of an account with a second factor")
	}
	addKey := func(key *webauthntest.Authenticator, code string) response {
		id, cred := ceremony(t, anon, "/api/auth/recover/options", map[string]string{"token": token}, key.Create)
		return anon.do("POST", "/api/auth/recover", map[string]any{"token": token, "code": code, "ceremony": id, "name": "New phone", "credential": cred}, nil)
	}
	want(t, "without the code", addKey(&webauthntest.Authenticator{Origin: "http://kipitid.test"}, ""), http.StatusBadRequest, "wrong_code")
	want(t, "with a recovery code", addKey(key, pk.RecoveryCodes[0]), http.StatusOK)
	if me := anon.me(); me.Email != "bo@kipitid.test" {
		t.Fatalf("signed in as %+v", me)
	}
	want(t, "the old session", bo.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "the link again", anon.do("POST", "/api/auth/recover/options", map[string]string{"token": token}, nil), http.StatusBadRequest, "invalid_reset")

	phone := app.client(t)
	id, cred = ceremony(t, phone, "/api/auth/passkey/options", map[string]any{}, key.Get)
	want(t, "the new passkey alone", phone.do("POST", "/api/auth/passkey", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusOK)
	app.clock.advance(step)
	want(t, "admin steps up", admin.do("POST", "/api/me/mfa", map[string]string{"code": app.code(admin)}, nil), http.StatusNoContent)
	if !has(audit(t, admin), "passkey_recovered", "bo@kipitid.test") {
		t.Error("not audited")
	}
}

// Bo lost his passkey and its recovery codes. The admin emails him a recovery link, which he alone gets: it removes
// what he lost and adds the passkey he makes now, with new codes.
func TestJourneyRecoveryLink(t *testing.T) {
	app := newTestApp(t, withMail)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	lost := &webauthntest.Authenticator{Origin: "http://kipitid.test"}
	id, cred := ceremony(t, bo, "/api/me/passkeys/options", map[string]string{"password": password}, lost.Create)
	want(t, "add", bo.do("POST", "/api/me/passkeys", map[string]any{"ceremony": id, "name": "Phone", "credential": cred}, nil), http.StatusCreated)
	boID := bo.me().ID

	want(t, "a member asks", bo.do("POST", "/api/admin/users/"+boID+"/recovery-link", map[string]bool{}, nil), http.StatusForbidden)
	want(t, "the admin sends it", admin.do("POST", "/api/admin/users/"+boID+"/recovery-link", map[string]bool{}, nil), http.StatusNoContent)
	token := tokenIn(t, app.lastLink(t, "bo@kipitid.test"))
	anon := app.client(t)
	key := &webauthntest.Authenticator{Origin: "http://kipitid.test"}
	var start struct{ Code bool }
	want(t, "options", anon.do("POST", "/api/auth/recover/options", map[string]string{"token": token}, &start), http.StatusOK)
	if start.Code {
		t.Error("a recovery link asks for a code")
	}
	id, cred = ceremony(t, anon, "/api/auth/recover/options", map[string]string{"token": token}, key.Create)
	var got struct{ RecoveryCodes []string }
	want(t, "recover", anon.do("POST", "/api/auth/recover", map[string]any{"token": token, "ceremony": id, "name": "New phone", "credential": cred}, &got), http.StatusOK)
	var mfa struct {
		Passkeys      []struct{ Name string }
		RecoveryCodes int
	}
	anon.do("GET", "/api/me/mfa", nil, &mfa)
	if len(got.RecoveryCodes) != 10 || len(mfa.Passkeys) != 1 || mfa.Passkeys[0].Name != "New phone" || mfa.RecoveryCodes != 10 {
		t.Errorf("after: %+v, %+v", got, mfa)
	}
	evs := audit(t, admin)
	if !has(evs, "recovery_link", "bo@kipitid.test") || !has(evs, "second_factors_removed", "bo@kipitid.test") {
		t.Errorf("audit = %+v", evs)
	}
}

// Without email, the admin can't send one; the operator prints one on the server, here for the last admin, who lost
// the authenticator app: a new password signs in without it, and the admin pages ask for a second factor again.
func TestJourneyRecoveryLinkCommand(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	want(t, "no email", admin.do("POST", "/api/admin/users/"+bo.me().ID+"/recovery-link", map[string]bool{}, nil), http.StatusBadRequest, "recovery_needs_email")

	var out strings.Builder
	if err := recoveryLink(context.Background(), app.cfg, "admin@kipitid.test", &out); err != nil || !strings.Contains(out.String(), "/reset-password#token=") {
		t.Fatalf("command: %q, %v", out.String(), err)
	}
	if err := recoveryLink(context.Background(), app.cfg, "nobody@kipitid.test", io.Discard); err == nil {
		t.Error("a link for nobody")
	}
	if err := recoveryLink(context.Background(), config.Config{DataDir: filepath.Join(t.TempDir(), "missing")}, "admin@kipitid.test", io.Discard); err == nil {
		t.Error("a link without a database")
	}
	t.Setenv("KIPITID_CLIENTS", "[")
	if err := run([]string{"recovery-link", "admin@kipitid.test"}); err == nil || strings.Contains(err.Error(), "usage") {
		t.Errorf("a broken configuration: %v", err)
	}

	anon := app.client(t)
	link := strings.Fields(out.String())[0]
	want(t, "new password", anon.do("POST", "/api/auth/password/reset", map[string]string{"token": tokenIn(t, link), "password": "a new password"}, nil), http.StatusOK)
	if me := anon.me(); me.Email != "admin@kipitid.test" || me.MFA {
		t.Fatalf("me = %+v", me)
	}
	want(t, "the admin pages", anon.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "mfa_setup_required")
}
