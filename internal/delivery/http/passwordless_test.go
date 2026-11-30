package http

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// Passkey-only: the setup makes the admin with a passkey, which answers with the recovery codes it brought and signs
// in; a password answers passwords_off.
func TestPasswordsOffRoutes(t *testing.T) {
	a := newAPI(t, config.Config{PasswordsOff: true}, nil)
	want(t, "setup with a password", do(a, req{method: "POST", path: "/api/auth/setup",
		body: `{"setupToken":"setup","email":"admin@b.c","name":"Admin","username":"boss","password":"` + pw + `"}`}), http.StatusForbidden, "passwords_off")
	w := do(a, req{method: "POST", path: "/api/auth/new-account/options", body: `{"label":"admin@b.c","name":"Admin"}`})
	var c auth.Ceremony
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != http.StatusOK || c.ID == "" {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	key := &webauthntest.Authenticator{Origin: "http://example.com"}
	cred, err := key.Create(c.Options)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"setupToken": "setup", "email": "admin@b.c", "name": "Admin", "username": "boss",
		"ceremony": c.ID, "passkeyName": "Laptop", "credential": json.RawMessage(cred)})
	w = do(a, req{method: "POST", path: "/api/auth/setup", body: string(body)})
	var got struct {
		Email         string
		MFA           bool
		RecoveryCodes []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusCreated || got.Email != "admin@b.c" ||
		len(got.RecoveryCodes) != 10 || cookieOf(w, sessionCookie) == nil {
		t.Fatalf("setup: %d %s", w.Code, w.Body)
	}
	admin := sessionOf(t, w).Value
	if w := do(a, req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK {
		t.Errorf("the admin pages: %d %s", w.Code, w.Body)
	}
	want(t, "password sign-in", do(a, req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`}),
		http.StatusForbidden, "passwords_off")
	var st struct{ PasswordsOff bool }
	if w := do(a, req{method: "GET", path: "/api/auth/state"}); json.Unmarshal(w.Body.Bytes(), &st) != nil || !st.PasswordsOff {
		t.Errorf("state: %s", w.Body)
	}
}
