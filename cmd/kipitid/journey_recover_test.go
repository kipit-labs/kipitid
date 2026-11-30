package main

import (
	"net/http"
	"testing"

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
