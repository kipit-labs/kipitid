package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// enroll turns TOTP on for the session's account and returns the secret and recovery codes; the session has then
// passed it.
func enroll(t *testing.T, a *API, session string) (string, []string) {
	t.Helper()
	w := do(a, req{method: "POST", path: "/api/me/totp", body: `{"password":"` + pw + `"}`, cookie: session})
	var setup auth.TOTPSetup
	if err := json.Unmarshal(w.Body.Bytes(), &setup); err != nil || w.Code != http.StatusOK {
		t.Fatalf("begin TOTP: %d %s", w.Code, w.Body)
	}
	w = do(a, req{method: "PUT", path: "/api/me/totp", body: `{"code":"` + auth.TOTPCode(setup.Secret, time.Now()) + `"}`, cookie: session})
	var codes struct{ RecoveryCodes []string }
	if err := json.Unmarshal(w.Body.Bytes(), &codes); err != nil || w.Code != http.StatusOK || len(codes.RecoveryCodes) != 10 {
		t.Fatalf("enable TOTP: %d %s", w.Code, w.Body)
	}
	return setup.Secret, codes.RecoveryCodes
}

func cookieOf(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if strings.TrimPrefix(c.Name, "__Host-") == name {
			return c
		}
	}
	return nil
}

// A right password on an account with a second factor sets no session: the pending sign-in rides in an HttpOnly
// cookie, which the second step needs.
func TestSecondStep(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	_, codes := enroll(t, a, setUp(t, a))
	login := `{"email":"admin@b.c","password":"` + pw + `"}`
	w := do(a, req{method: "POST", path: "/api/auth/login", body: login})
	pending := cookieOf(w, mfaCookie)
	if w.Code != http.StatusAccepted || w.Body.String() != `{"mfa":["totp","recovery"]}`+"\n" || cookieOf(w, sessionCookie) != nil || cookieOf(w, deviceCookie) != nil ||
		pending == nil || !pending.HttpOnly || pending.MaxAge != int(auth.SecondStepTTL.Seconds()) {
		t.Fatalf("login: %d %s %v", w.Code, w.Body, w.Result().Cookies())
	}
	withPending := map[string]string{"Cookie": pending.Name + "=" + pending.Value}
	w = do(a, req{method: "GET", path: "/api/auth/state", header: withPending})
	if !strings.Contains(w.Body.String(), `"mfa":["totp","recovery"]`) || !strings.Contains(w.Body.String(), `"passkeys":true`) {
		t.Errorf("state: %s", w.Body)
	}
	want(t, "another browser", do(a, req{method: "POST", path: "/api/auth/mfa", body: `{"code":"123456"}`}), http.StatusUnauthorized, "sign_in_expired")
	want(t, "wrong code", do(a, req{method: "POST", path: "/api/auth/mfa", body: `{"code":"000000"}`, header: withPending}), http.StatusBadRequest, "wrong_code")
	want(t, "unknown field", do(a, req{method: "POST", path: "/api/auth/mfa", body: `{"totp":"1"}`, header: withPending}), http.StatusBadRequest, "invalid_body")
	want(t, "passkey options without one", do(a, req{method: "POST", path: "/api/auth/mfa/options", body: `{}`, header: withPending}),
		http.StatusBadRequest, "no_passkey")
	w = do(a, req{method: "POST", path: "/api/auth/mfa", body: `{"code":"` + codes[0] + `"}`, header: withPending})
	if w.Code != http.StatusOK || cookieOf(w, sessionCookie) == nil || cookieOf(w, deviceCookie) == nil || cookieOf(w, mfaCookie).MaxAge >= 0 {
		t.Fatalf("second step: %d %s %v", w.Code, w.Body, w.Result().Cookies())
	}
	want(t, "the step is over", do(a, req{method: "POST", path: "/api/auth/mfa", body: `{"code":"1"}`, header: withPending}), http.StatusUnauthorized, "sign_in_expired")
}

// Signing out on the second step ("use another account") drops the waiting sign-in.
func TestLogoutDropsSecondStep(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	enroll(t, a, setUp(t, a))
	pending := cookieOf(do(a, req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`}), mfaCookie)
	w := do(a, req{method: "POST", path: "/api/auth/logout", header: map[string]string{"Cookie": pending.Name + "=" + pending.Value}})
	if c := cookieOf(w, mfaCookie); w.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout: %d %v", w.Code, w.Result().Cookies())
	}
}

// A signed-in browser signing in again (an app's prompt=login) sees the second step it waits on.
func TestStateWhileSignedInAgain(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	session := setUp(t, a)
	enroll(t, a, session)
	pending := cookieOf(do(a, req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`, cookie: session}), mfaCookie)
	w := do(a, req{method: "GET", path: "/api/auth/state", cookie: session, header: map[string]string{"Cookie": pending.Name + "=" + pending.Value}})
	if !strings.Contains(w.Body.String(), `"mfa":["totp","recovery"]`) || !strings.Contains(w.Body.String(), `"user":`) {
		t.Errorf("state: %s", w.Body)
	}
}

// Admin routes need a second factor, passed within minutes; members are refused first, whatever they have.
func TestAdminGate(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	want(t, "no second factor", do(a, req{method: "GET", path: "/api/admin/users", cookie: admin}), http.StatusForbidden, "mfa_setup_required")
	enroll(t, a, admin)
	if w := do(a, req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mfa":true`) {
		t.Fatalf("enrolled: %d %s", w.Code, w.Body)
	}
	want(t, "step-up, wrong code", do(a, req{method: "POST", path: "/api/me/mfa", body: `{"code":"000000"}`, cookie: admin}), http.StatusBadRequest, "wrong_code")
	want(t, "step-up with a passkey, none", do(a, req{method: "POST", path: "/api/me/mfa/options", body: `{}`, cookie: admin}), http.StatusBadRequest, "no_passkey")
}

// Wrong codes count against the IP like wrong passwords.
func TestWrongCodesLimited(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	var w *httptest.ResponseRecorder
	for i := range 11 {
		w = do(a, req{method: "POST", path: "/api/me/mfa", body: `{"code":"00000` + fmt.Sprint(i%10) + `"}`, cookie: admin})
	}
	want(t, "11th", w, http.StatusTooManyRequests, "too_many_attempts")
}

// Anyone may start a passkey sign-in, which the server keeps in memory: each start counts against the IP.
func TestCeremoniesLimited(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	var w *httptest.ResponseRecorder
	for range 31 {
		w = do(a, req{method: "POST", path: "/api/auth/passkey/options", body: `{}`})
	}
	want(t, "31st", w, http.StatusTooManyRequests, "too_many_attempts")
}

// Passkeys over HTTP, with a software authenticator at the app's origin: add one, sign in with it alone.
func TestPasskeyRoutes(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	key := &webauthntest.Authenticator{Origin: "http://example.com"}
	want(t, "wrong password", do(a, req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"nope"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	w := do(a, req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"` + pw + `"}`, cookie: admin})
	var c auth.Ceremony
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || c.ID == "" {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	cred, err := key.Create(c.Options)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{"ceremony": c.ID, "name": "Laptop", "credential": json.RawMessage(cred)})
	w = do(a, req{method: "POST", path: "/api/me/passkeys", body: string(body), cookie: admin})
	var p struct{ ID, Name string }
	// The account's first second factor: it brings the recovery codes.
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusCreated || p.Name != "Laptop" ||
		!strings.Contains(w.Body.String(), `"recoveryCodes":["`) {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	want(t, "rename", do(a, req{method: "PATCH", path: "/api/me/passkeys/" + p.ID, body: `{"name":""}`, cookie: admin}), http.StatusBadRequest, "passkey_name")
	if w := do(a, req{method: "PATCH", path: "/api/me/passkeys/" + p.ID, body: `{"name":"Work laptop"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("rename: %d %s", w.Code, w.Body)
	}
	if w := do(a, req{method: "GET", path: "/api/me/mfa", cookie: admin}); !strings.Contains(w.Body.String(), `"name":"Work laptop"`) {
		t.Errorf("state: %s", w.Body)
	}
	// Adding it passed it: the admin acts at once.
	if w := do(a, req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK {
		t.Errorf("admin after adding a passkey: %d %s", w.Code, w.Body)
	}

	w = do(a, req{method: "POST", path: "/api/auth/passkey/options", body: `{}`})
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	assertion, _ := key.Get(c.Options)
	body, _ = json.Marshal(passkeyAnswer{Ceremony: c.ID, Credential: assertion})
	w = do(a, req{method: "POST", path: "/api/auth/passkey", body: string(body)})
	if w.Code != http.StatusOK || cookieOf(w, sessionCookie) == nil || !strings.Contains(w.Body.String(), `"email":"admin@b.c"`) {
		t.Fatalf("passkey sign-in: %d %s", w.Code, w.Body)
	}
	want(t, "replayed", do(a, req{method: "POST", path: "/api/auth/passkey", body: string(body)}), http.StatusBadRequest, "passkey_refused")
	want(t, "delete, wrong password", do(a, req{method: "DELETE", path: "/api/me/passkeys/" + p.ID, body: `{"password":"nope"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	if w := do(a, req{method: "DELETE", path: "/api/me/passkeys/" + p.ID, body: `{"password":"` + pw + `"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	want(t, "disable TOTP that is off", do(a, req{method: "DELETE", path: "/api/me/totp", body: `{"password":"` + pw + `"}`, cookie: admin}),
		http.StatusConflict, "totp_off")
}
