package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// A reset link adds a passkey and signs in with it, showing the recovery codes it brought; a wrong link counts
// against the IP.
func TestRecoverRoutes(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	ana := a.user(t, invite(t, a, admin, "ana@b.c"))
	link, _, err := a.svc.PasswordLink(ctx, a.user(t, admin), ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(link)

	want(t, "a wrong link", a.do(req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"nope"}`}), http.StatusBadRequest, "invalid_reset")
	w := a.do(req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"` + token + `"}`})
	var st accounts.RecoveryStart
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK || st.ID == "" || st.Code {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	body := func(token string) string {
		b, _ := json.Marshal(map[string]any{"token": token, "ceremony": st.ID, "name": "Phone",
			"credential": json.RawMessage(accountstest.Answer(st.Options, "k1", ana.ID))})
		return string(b)
	}
	want(t, "no body", a.do(req{method: "POST", path: "/api/auth/recover", body: `[`}), http.StatusBadRequest, "invalid_body")
	want(t, "another link", a.do(req{method: "POST", path: "/api/auth/recover", body: body("nope")}), http.StatusBadRequest, "invalid_reset")
	w = a.do(req{method: "POST", path: "/api/auth/recover", body: body(token)})
	var got struct {
		Email         string
		RecoveryCodes []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.Email != "ana@b.c" ||
		len(got.RecoveryCodes) != 10 || cookieOf(w, "_session") == nil || cookieOf(w, "_device") == nil {
		t.Fatalf("recover: %d %s", w.Code, w.Body)
	}

	for range 8 {
		a.do(req{method: "POST", path: "/api/auth/recover", body: body(token)})
	}
	want(t, "the 12th try", a.do(req{method: "POST", path: "/api/auth/recover", body: body(token)}), http.StatusTooManyRequests, "too_many_attempts")
	for range 30 {
		w = a.do(req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"` + token + `"}`})
	}
	want(t, "31st start", w, http.StatusTooManyRequests, "too_many_attempts")
}

// Passkey-only: the setup makes the admin with a passkey, which answers with the recovery codes it brought and signs
// in; a password answers passwords_off.
func TestPasswordsOffRoutes(t *testing.T) {
	a := newApp(t, config{opts: accounts.Options[user]{PasswordsOff: true}})
	want(t, "setup with a password", a.do(req{method: "POST", path: "/api/auth/setup",
		body: `{"setupToken":"setup","email":"admin@b.c","name":"Admin","username":"boss","password":"` + pw + `"}`}), http.StatusForbidden, "passwords_off")
	c := ceremony(t, a.do(req{method: "POST", path: "/api/auth/new-account/options", body: `{"label":"admin@b.c","name":"Admin"}`}))
	w := a.do(req{method: "POST", path: "/api/auth/setup", body: answer(c, "", map[string]any{"setupToken": "setup", "email": "admin@b.c",
		"name": "Admin", "username": "boss", "passkeyName": "Laptop"})})
	var got struct {
		Email         string
		MFA           bool
		RecoveryCodes []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusCreated || got.Email != "admin@b.c" ||
		len(got.RecoveryCodes) != 10 || cookieOf(w, "_session") == nil {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	admin := sessionOf(t, w).Value
	if w := a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK {
		t.Errorf("the admin pages: %d %s", w.Code, w.Body)
	}
	want(t, "password sign-in", a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`}),
		http.StatusForbidden, "passwords_off")
	var st struct{ PasswordsOff bool }
	if w := a.do(req{method: "GET", path: "/api/auth/state"}); json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.PasswordsOff {
		t.Errorf("state: %s", w.Body)
	}
}
