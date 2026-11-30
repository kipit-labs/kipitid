package http

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// A reset link adds a passkey and signs in with it, showing the recovery codes it brought; a wrong link counts
// against the IP.
func TestRecoverRoutes(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	ctx := context.Background()
	admin, _, err := a.auth.Authenticate(ctx, setUp(t, a))
	if err != nil {
		t.Fatal(err)
	}
	inv, _ := a.auth.CreateInvite(ctx, admin, "ana@b.c", false)
	ana, _, err := a.auth.AcceptInvite(ctx, tokenOf(inv.Link), "Ana", "ana.b", pw)
	if err != nil {
		t.Fatal(err)
	}
	link, _, err := a.auth.PasswordLink(ctx, admin, ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(link)

	want(t, "a wrong link", do(a, req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"nope"}`}), http.StatusBadRequest, "invalid_reset")
	w := do(a, req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"` + token + `"}`})
	var st auth.RecoveryStart
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || w.Code != http.StatusOK || st.ID == "" || st.Code {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	key := &webauthntest.Authenticator{Origin: "http://example.com"}
	cred, err := key.Create(st.Options)
	if err != nil {
		t.Fatal(err)
	}
	body := func(token string) string {
		b, _ := json.Marshal(map[string]any{"token": token, "ceremony": st.ID, "name": "Phone", "credential": json.RawMessage(cred)})
		return string(b)
	}
	want(t, "no body", do(a, req{method: "POST", path: "/api/auth/recover", body: `[`}), http.StatusBadRequest, "invalid_body")
	want(t, "another link", do(a, req{method: "POST", path: "/api/auth/recover", body: body("nope")}), http.StatusBadRequest, "invalid_reset")
	w = do(a, req{method: "POST", path: "/api/auth/recover", body: body(token)})
	var got struct {
		User          struct{ Email string }
		RecoveryCodes []string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.User.Email != "ana@b.c" ||
		len(got.RecoveryCodes) != 10 || cookieOf(w, sessionCookie) == nil || cookieOf(w, deviceCookie) == nil {
		t.Fatalf("recover: %d %s", w.Code, w.Body)
	}

	for range 8 {
		do(a, req{method: "POST", path: "/api/auth/recover", body: body(token)})
	}
	want(t, "the 12th try", do(a, req{method: "POST", path: "/api/auth/recover", body: body(token)}), http.StatusTooManyRequests, "too_many_attempts")
	for range 30 {
		w = do(a, req{method: "POST", path: "/api/auth/recover/options", body: `{"token":"` + token + `"}`})
	}
	want(t, "31st start", w, http.StatusTooManyRequests, "too_many_attempts")
}
