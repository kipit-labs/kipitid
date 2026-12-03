package accountshttp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// A right password on an account with a second factor sets no session: the pending sign-in rides in an HttpOnly
// cookie, which the second step needs.
func TestSecondStep(t *testing.T) {
	a := newApp(t, config{})
	_, codes := a.enroll(t, a.setUp(t))
	login := `{"email":"admin@b.c","password":"` + pw + `"}`
	w := a.do(req{method: "POST", path: "/api/auth/login", body: login})
	pending := cookieOf(w, "_mfa")
	if w.Code != http.StatusAccepted || w.Body.String() != `{"mfa":["totp","recovery"]}`+"\n" || cookieOf(w, "_session") != nil ||
		cookieOf(w, "_device") != nil || pending == nil || !pending.HttpOnly || pending.MaxAge != int(accounts.SecondStepTTL.Seconds()) {
		t.Fatalf("login: %d %s %v", w.Code, w.Body, w.Result().Cookies())
	}
	withPending := with(pending)
	w = a.do(req{method: "GET", path: "/api/auth/state", header: withPending})
	if !strings.Contains(w.Body.String(), `"mfa":["totp","recovery"]`) || !strings.Contains(w.Body.String(), `"passkeys":true`) {
		t.Errorf("state: %s", w.Body)
	}
	want(t, "another browser", a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"code":"123456"}`}), http.StatusUnauthorized, "sign_in_expired")
	want(t, "wrong code", a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"code":"000000"}`, header: withPending}), http.StatusBadRequest, "wrong_code")
	want(t, "unknown field", a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"totp":"1"}`, header: withPending}), http.StatusBadRequest, "invalid_body")
	want(t, "passkey options without one", a.do(req{method: "POST", path: "/api/auth/mfa/options", body: `{}`, header: withPending}),
		http.StatusBadRequest, "no_passkey")
	w = a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"code":"` + codes[0] + `"}`, header: withPending})
	if w.Code != http.StatusOK || cookieOf(w, "_session") == nil || cookieOf(w, "_device") == nil || cookieOf(w, "_mfa").MaxAge >= 0 {
		t.Fatalf("second step: %d %s %v", w.Code, w.Body, w.Result().Cookies())
	}
	want(t, "the step is over", a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"code":"1"}`, header: withPending}), http.StatusUnauthorized, "sign_in_expired")
}

// Signing out on the second step ("use another account") drops the waiting sign-in.
func TestLogoutDropsSecondStep(t *testing.T) {
	a := newApp(t, config{})
	a.enroll(t, a.setUp(t))
	pending := cookieOf(a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`}), "_mfa")
	w := a.do(req{method: "POST", path: "/api/auth/logout", header: with(pending)})
	if c := cookieOf(w, "_mfa"); w.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 {
		t.Fatalf("logout: %d %v", w.Code, w.Result().Cookies())
	}
	want(t, "the step is gone", a.do(req{method: "POST", path: "/api/auth/mfa", body: `{"code":"1"}`, header: with(pending)}),
		http.StatusUnauthorized, "sign_in_expired")
}

// A signed-in browser signing in again (an app's prompt=login) sees the second step it waits on.
func TestStateWhileSignedInAgain(t *testing.T) {
	a := newApp(t, config{})
	session := a.setUp(t)
	a.enroll(t, session)
	pending := cookieOf(a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`, cookie: session}), "_mfa")
	w := a.do(req{method: "GET", path: "/api/auth/state", cookie: session, header: with(pending)})
	if !strings.Contains(w.Body.String(), `"mfa":["totp","recovery"]`) || !strings.Contains(w.Body.String(), `"user":`) {
		t.Errorf("state: %s", w.Body)
	}
}

// Admin routes need a second factor, passed within minutes; members are refused first, whatever they have.
func TestAdminGate(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	want(t, "no second factor", a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}), http.StatusForbidden, "mfa_setup_required")
	a.enroll(t, admin)
	if w := a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mfa":true`) {
		t.Fatalf("enrolled: %d %s", w.Code, w.Body)
	}
	want(t, "step-up, wrong code", a.do(req{method: "POST", path: "/api/me/mfa", body: `{"code":"000000"}`, cookie: admin}), http.StatusBadRequest, "wrong_code")
	want(t, "step-up with a passkey, none", a.do(req{method: "POST", path: "/api/me/mfa/options", body: `{}`, cookie: admin}), http.StatusBadRequest, "no_passkey")
	a.clock.Advance(accounts.AdminMFAWindow + 1)
	want(t, "passed too long ago", a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}), http.StatusForbidden, "step_up_required")
	want(t, "the app's admin route too", a.do(req{method: "GET", path: "/api/admin/stats", cookie: admin}), http.StatusForbidden, "step_up_required")
}

// Wrong codes count against the IP like wrong passwords.
func TestWrongCodesLimited(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	var w *httptest.ResponseRecorder
	for i := range 11 {
		w = a.do(req{method: "POST", path: "/api/me/mfa", body: `{"code":"00000` + fmt.Sprint(i%10) + `"}`, cookie: admin})
	}
	want(t, "11th", w, http.StatusTooManyRequests, "too_many_attempts")
}

// Anyone may start a passkey sign-in, which the server keeps in memory: each start counts against the IP.
func TestCeremoniesLimited(t *testing.T) {
	a := newApp(t, config{})
	var w *httptest.ResponseRecorder
	for range 31 {
		w = a.do(req{method: "POST", path: "/api/auth/passkey/options", body: `{}`})
	}
	want(t, "31st", w, http.StatusTooManyRequests, "too_many_attempts")
}

// ceremony reads a ceremony's answer.
func ceremony(t *testing.T, w *httptest.ResponseRecorder) accounts.Ceremony {
	t.Helper()
	var c accounts.Ceremony
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || w.Code != http.StatusOK || c.ID == "" {
		t.Fatalf("options: %d %s", w.Code, w.Body)
	}
	return c
}

// answer is the passkey answer body to ceremony c with key k1 of account userID, and fields of the route's own.
func answer(c accounts.Ceremony, userID string, fields map[string]any) string {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["ceremony"], fields["credential"] = c.ID, json.RawMessage(accountstest.Answer(c.Options, "k1", userID))
	b, _ := json.Marshal(fields)
	return string(b)
}

// Passkeys over HTTP: add one, sign in with it alone.
func TestPasskeyRoutes(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	adminID := a.user(t, admin).ID
	want(t, "wrong password", a.do(req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"nope"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	c := ceremony(t, a.do(req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"` + pw + `"}`, cookie: admin}))
	w := a.do(req{method: "POST", path: "/api/me/passkeys", body: answer(c, adminID, map[string]any{"name": "Laptop"}), cookie: admin})
	var p struct{ ID, Name string }
	// The account's first second factor: it brings the recovery codes.
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusCreated || p.Name != "Laptop" ||
		!strings.Contains(w.Body.String(), `"recoveryCodes":["`) {
		t.Fatalf("add: %d %s", w.Code, w.Body)
	}
	want(t, "rename", a.do(req{method: "PATCH", path: "/api/me/passkeys/" + p.ID, body: `{"name":""}`, cookie: admin}), http.StatusBadRequest, "passkey_name")
	if w := a.do(req{method: "PATCH", path: "/api/me/passkeys/" + p.ID, body: `{"name":"Work laptop"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("rename: %d %s", w.Code, w.Body)
	}
	if w := a.do(req{method: "GET", path: "/api/me/mfa", cookie: admin}); !strings.Contains(w.Body.String(), `"name":"Work laptop"`) {
		t.Errorf("state: %s", w.Body)
	}
	// Adding it passed it: the admin acts at once.
	if w := a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}); w.Code != http.StatusOK {
		t.Errorf("admin after adding a passkey: %d %s", w.Code, w.Body)
	}

	c = ceremony(t, a.do(req{method: "POST", path: "/api/auth/passkey/options", body: `{}`}))
	body := answer(c, adminID, nil)
	w = a.do(req{method: "POST", path: "/api/auth/passkey", body: body})
	if w.Code != http.StatusOK || cookieOf(w, "_session") == nil || !strings.Contains(w.Body.String(), `"email":"admin@b.c"`) {
		t.Fatalf("passkey sign-in: %d %s", w.Code, w.Body)
	}
	want(t, "replayed", a.do(req{method: "POST", path: "/api/auth/passkey", body: body}), http.StatusBadRequest, "passkey_refused")
	c = ceremony(t, a.do(req{method: "POST", path: "/api/me/mfa/options", body: `{}`, cookie: admin}))
	if w := a.do(req{method: "POST", path: "/api/me/mfa", body: answer(c, adminID, nil), cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("step-up with the passkey: %d %s", w.Code, w.Body)
	}
	want(t, "delete, wrong password", a.do(req{method: "DELETE", path: "/api/me/passkeys/" + p.ID, body: `{"password":"nope"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	if w := a.do(req{method: "DELETE", path: "/api/me/passkeys/" + p.ID, body: `{"password":"` + pw + `"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", w.Code, w.Body)
	}
	want(t, "disable TOTP that is off", a.do(req{method: "DELETE", path: "/api/me/totp", body: `{"password":"` + pw + `"}`, cookie: admin}),
		http.StatusConflict, "totp_off")
}

// The second step passes with a passkey too, from its own options.
func TestSecondStepWithPasskey(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	adminID := a.user(t, admin).ID
	c := ceremony(t, a.do(req{method: "POST", path: "/api/me/passkeys/options", body: `{"password":"` + pw + `"}`, cookie: admin}))
	a.do(req{method: "POST", path: "/api/me/passkeys", body: answer(c, adminID, map[string]any{"name": "Laptop"}), cookie: admin})
	pending := cookieOf(a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"admin@b.c","password":"` + pw + `"}`}), "_mfa")
	c = ceremony(t, a.do(req{method: "POST", path: "/api/auth/mfa/options", body: `{}`, header: with(pending)}))
	if w := a.do(req{method: "POST", path: "/api/auth/mfa", body: answer(c, adminID, nil), header: with(pending)}); w.Code != http.StatusOK ||
		cookieOf(w, "_session") == nil {
		t.Fatalf("second step: %d %s", w.Code, w.Body)
	}
}

// TOTP is turned on with the password and a first code, off with both; a wrong password counts.
func TestTOTPRoutes(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	want(t, "begin, wrong password", a.do(req{method: "POST", path: "/api/me/totp", body: `{"password":"nope"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	secret, _ := a.enroll(t, admin)
	if w := a.do(req{method: "GET", path: "/api/me/mfa", cookie: admin}); !strings.Contains(w.Body.String(), `"totp":true`) {
		t.Errorf("state: %s", w.Body)
	}
	a.clock.Advance(30 * time.Second)
	body := `{"password":"` + pw + `","code":"` + accounts.TOTPCode(secret, a.clock.Now()) + `"}`
	if w := a.do(req{method: "DELETE", path: "/api/me/totp", body: body, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
}
