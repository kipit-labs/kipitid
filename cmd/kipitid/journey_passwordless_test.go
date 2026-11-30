package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
)

func passkeyOnly(c *config.Config) {
	withMail(c)
	c.PasswordsOff = true
	c.RegistrationEnabled = true
}

// newAccount makes the account at path (setup, sign-up, an invite) with key's passkey, body its other fields, and
// returns the recovery codes the passkey brought.
func newAccount(t *testing.T, c *client, path string, key *webauthntest.Authenticator, body map[string]any) []string {
	t.Helper()
	id, cred := ceremony(t, c, "/api/auth/new-account/options", map[string]string{"label": "someone", "name": "Someone"}, key.Create)
	body["ceremony"], body["passkeyName"], body["credential"] = id, "Phone", cred
	var got struct{ RecoveryCodes []string }
	want(t, path, c.do("POST", path, body, &got), http.StatusCreated)
	if len(got.RecoveryCodes) != 10 {
		t.Fatalf("%s: recovery codes %v", path, got.RecoveryCodes)
	}
	return got.RecoveryCodes
}

func passkeyKey() *webauthntest.Authenticator {
	return &webauthntest.Authenticator{Origin: "http://kipitid.test"}
}

// A passkey-only kipitid: the admin, an invitee and someone signing up each make their account with a passkey, which
// signs them in from then on; no password signs in, and what took one takes the passkey passed lately.
func TestJourneyPasskeyOnly(t *testing.T) {
	app := newTestApp(t, passkeyOnly)
	admin := app.client(t)
	want(t, "setup with a password", admin.do("POST", "/api/auth/setup",
		map[string]string{"setupToken": setupToken, "email": "admin@kipitid.test", "name": "Admin", "username": "admin.k", "password": password}, nil),
		http.StatusForbidden, "passwords_off")
	newAccount(t, admin, "/api/auth/setup", passkeyKey(), map[string]any{"setupToken": setupToken, "email": "admin@kipitid.test", "name": "Admin", "username": "admin.k"})
	want(t, "the admin pages at once", admin.do("GET", "/api/admin/users", nil, nil), http.StatusOK)

	_, token := invite(t, admin, "ana@kipitid.test")
	ana := app.client(t)
	anaKey := passkeyKey()
	newAccount(t, ana, "/api/invites/accept", anaKey, map[string]any{"token": token, "name": "Ana", "username": "ana"})
	if me := ana.me(); me.Email != "ana@kipitid.test" || !me.MFA {
		t.Fatalf("me = %+v", me)
	}
	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	want(t, "password sign-in", ana.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": password}, nil),
		http.StatusForbidden, "passwords_off")
	id, cred := ceremony(t, ana, "/api/auth/passkey/options", map[string]any{}, anaKey.Get)
	want(t, "passkey sign-in", ana.do("POST", "/api/auth/passkey", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusOK)

	// Adding a passkey takes no password: the one passed at sign-in, lately; later, a step-up.
	second := passkeyKey()
	id, cred = ceremony(t, ana, "/api/me/passkeys/options", map[string]string{}, second.Create)
	want(t, "add a passkey", ana.do("POST", "/api/me/passkeys", map[string]any{"ceremony": id, "name": "Laptop", "credential": cred}, nil), http.StatusCreated)
	app.clock.advance(15 * time.Minute)
	want(t, "later", ana.do("POST", "/api/me/passkeys/options", map[string]string{}, nil), http.StatusForbidden, "step_up_required")
	id, cred = ceremony(t, ana, "/api/me/mfa/options", map[string]any{}, second.Get)
	want(t, "step up", ana.do("POST", "/api/me/mfa", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusNoContent)
	want(t, "delete the account", ana.do("DELETE", "/api/me", map[string]string{}, nil), http.StatusNoContent)

	// Sign-up with email: the passkey is made when the link is opened.
	zoe := app.client(t)
	want(t, "sign up", zoe.do("POST", "/api/auth/register", map[string]string{"email": "zoe@kipitid.test", "name": "Zoé", "username": "zoe"}, nil),
		http.StatusAccepted)
	app.wait()
	newAccount(t, zoe, "/api/auth/register/verify", passkeyKey(), map[string]any{"token": tokenIn(t, app.lastLink(t, "zoe@kipitid.test"))})
	if me := zoe.me(); me.Username != "zoe" || !me.MFA {
		t.Errorf("me = %+v", me)
	}

	// Lost the passkey: the emailed link adds one, with a recovery code, as with passwords on.
	want(t, "lost", zoe.do("POST", "/api/auth/password/forgot", map[string]string{"email": "zoe@kipitid.test"}, nil), http.StatusNoContent)
	app.wait()
	if m := app.mail.sent[len(app.mail.sent)-1]; m.subject != "Add a passkey to your kipitid account" {
		t.Errorf("email %q", m.subject)
	}
}

// Passkey-only needs passkeys: at an IP address, kipitid doesn't start.
func TestWirePasswordsOffNeedsPasskeys(t *testing.T) {
	cfg := config.Config{SetupToken: setupToken, AppURL: "http://192.0.2.1:8080", DataDir: t.TempDir(), PasswordsOff: true}
	st, err := sqlite.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := wire(context.Background(), cfg, st, nil, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Error("passkey-only without passkeys")
	}
}
