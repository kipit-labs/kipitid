package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/infrastructure/webauthn/webauthntest"
)

const step = 30 * time.Second // a TOTP code works once: the next one is a step later

func login(c *client, email string) response {
	c.t.Helper()
	return c.do("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil)
}

// wantSecondStep checks r asks for the second step by methods.
func wantSecondStep(t *testing.T, r response, methods ...string) {
	t.Helper()
	var b struct{ MFA []string }
	_ = json.Unmarshal(r.body, &b)
	if r.status != http.StatusAccepted || !slices.Equal(b.MFA, methods) {
		t.Fatalf("second step: %d %s, want %v", r.status, r, methods)
	}
}

// Ana sets up an authenticator app: her password alone no longer signs her in. A code from the app does, once; a
// recovery code does when the phone is lost, once too. Turning it off takes a code.
func TestJourneyTOTP(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	want(t, "begin, wrong password", ana.do("POST", "/api/me/totp", map[string]string{"password": "not my password"}, nil), http.StatusBadRequest, "wrong_password")
	codes := app.enroll(t, ana)
	var st struct {
		TOTP          bool
		RecoveryCodes int
	}
	ana.do("GET", "/api/me/mfa", nil, &st)
	if !st.TOTP || st.RecoveryCodes != 10 || !ana.me().MFA {
		t.Fatalf("mfa = %+v", st)
	}
	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)

	wantSecondStep(t, login(ana, "ana@kipitid.test"), "totp", "recovery")
	want(t, "no session yet", ana.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	var state struct{ MFA []string }
	ana.do("GET", "/api/auth/state", nil, &state)
	if !slices.Equal(state.MFA, []string{"totp", "recovery"}) {
		t.Errorf("state = %+v", state)
	}
	want(t, "the code that turned it on", ana.do("POST", "/api/auth/mfa", map[string]string{"code": ana.used}, nil), http.StatusBadRequest, "code_used")
	app.clock.advance(step)
	want(t, "another browser", app.client(t).do("POST", "/api/auth/mfa", map[string]string{"code": app.code(ana)}, nil),
		http.StatusUnauthorized, "sign_in_expired")
	want(t, "code", ana.do("POST", "/api/auth/mfa", map[string]string{"code": app.code(ana)}, nil), http.StatusOK)
	if me := ana.me(); me.Email != "ana@kipitid.test" {
		t.Fatalf("me = %+v", me)
	}

	phone := app.client(t)
	wantSecondStep(t, login(phone, "ana@kipitid.test"), "totp", "recovery")
	want(t, "recovery code", phone.do("POST", "/api/auth/mfa", map[string]string{"code": strings.ToUpper(codes[0])}, nil), http.StatusOK)
	laptop := app.client(t)
	wantSecondStep(t, login(laptop, "ana@kipitid.test"), "totp", "recovery")
	want(t, "the same recovery code", laptop.do("POST", "/api/auth/mfa", map[string]string{"code": codes[0]}, nil), http.StatusBadRequest, "wrong_code")
	ana.do("GET", "/api/me/mfa", nil, &st)
	if st.RecoveryCodes != 9 {
		t.Errorf("codes left = %d", st.RecoveryCodes)
	}

	app.clock.advance(step)
	want(t, "off, wrong code", ana.do("DELETE", "/api/me/totp", map[string]string{"code": "000000"}, nil), http.StatusBadRequest, "wrong_code")
	want(t, "off", ana.do("DELETE", "/api/me/totp", map[string]string{"code": app.code(ana)}, nil), http.StatusNoContent)
	want(t, "the password alone", login(laptop, "ana@kipitid.test"), http.StatusOK)

	evs := audit(t, admin)
	for _, kind := range []string{"totp_enabled", "recovery_code_used", "mfa_failed", "totp_disabled"} {
		if !has(evs, kind, "ana@kipitid.test") {
			t.Errorf("no %s: %+v", kind, evs)
		}
	}
}

// Five wrong codes lock the second step of the account, the right code too, as wrong passwords lock the first.
func TestJourneySecondStepLockout(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	thief := app.client(t)
	wantSecondStep(t, login(thief, "admin@kipitid.test"), "totp", "recovery")
	for range 5 {
		want(t, "guess", thief.do("POST", "/api/auth/mfa", map[string]string{"code": "123456"}, nil), http.StatusBadRequest, "wrong_code")
	}
	app.clock.advance(step)
	want(t, "locked", thief.do("POST", "/api/auth/mfa", map[string]string{"code": app.code(admin)}, nil), http.StatusTooManyRequests, "mfa_locked")
	evs := audit(t, admin)
	if evs[0].Kind != "locked" || evs[1].Kind != "mfa_failed" || evs[1].Email != "admin@kipitid.test" {
		t.Errorf("audit = %+v", evs[:2])
	}
}

// An admin's second factor lets them act for 15 minutes; then they confirm it's them again (a step-up) before the next
// admin action.
func TestJourneyStepUp(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	want(t, "fresh", admin.do("GET", "/api/admin/users", nil, nil), http.StatusOK)
	app.clock.advance(15 * time.Minute)
	want(t, "15 minutes later", admin.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "step_up_required")
	want(t, "account pages still work", admin.do("GET", "/api/me/sessions", nil, nil), http.StatusOK)
	want(t, "wrong code", admin.do("POST", "/api/me/mfa", map[string]string{"code": "000000"}, nil), http.StatusBadRequest, "wrong_code")
	want(t, "step up", admin.do("POST", "/api/me/mfa", map[string]string{"code": app.code(admin)}, nil), http.StatusNoContent)
	want(t, "after the step-up", admin.do("GET", "/api/admin/users", nil, nil), http.StatusOK)
	if !has(audit(t, admin), "step_up", "admin@kipitid.test") {
		t.Error("step-up not audited")
	}
	// A new sign-in with the second factor counts the same.
	app.clock.advance(15 * time.Minute)
	other := app.client(t)
	wantSecondStep(t, login(other, "admin@kipitid.test"), "totp", "recovery")
	want(t, "code", other.do("POST", "/api/auth/mfa", map[string]string{"code": app.code(admin)}, nil), http.StatusOK)
	want(t, "signed in with it", other.do("GET", "/api/admin/audit", nil, nil), http.StatusOK)
}

// ceremony runs a passkey ceremony: options from start, the authenticator's answer by answer.
func ceremony(t *testing.T, c *client, start string, body any, answer func([]byte) ([]byte, error)) (string, json.RawMessage) {
	t.Helper()
	var opts struct {
		Ceremony string
		Options  json.RawMessage
	}
	want(t, start, c.do("POST", start, body, &opts), http.StatusOK)
	cred, err := answer(opts.Options)
	if err != nil {
		t.Fatal(err)
	}
	return opts.Ceremony, cred
}

// Bo adds a passkey: it signs him in alone, without his email or password, and finishes a password sign-in as a
// second factor, as do the recovery codes it came with. As admin, it is his second factor for a step-up too.
func TestJourneyPasskeys(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	key := &webauthntest.Authenticator{Origin: "http://kipitid.test", Synced: true}
	id, cred := ceremony(t, bo, "/api/me/passkeys/options", map[string]string{"password": password}, key.Create)
	var pk struct {
		ID, Name      string
		RecoveryCodes []string
	}
	want(t, "add", bo.do("POST", "/api/me/passkeys", map[string]any{"ceremony": id, "name": "Phone", "credential": cred}, &pk), http.StatusCreated)
	if len(pk.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes %v", pk.RecoveryCodes)
	}
	want(t, "sign out", bo.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)

	id, cred = ceremony(t, bo, "/api/auth/passkey/options", map[string]any{}, key.Get)
	want(t, "passkey alone", bo.do("POST", "/api/auth/passkey", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusOK)
	if me := bo.me(); me.Email != "bo@kipitid.test" || !me.MFA {
		t.Fatalf("me = %+v", me)
	}

	tablet := app.client(t)
	wantSecondStep(t, login(tablet, "bo@kipitid.test"), "recovery", "passkey")
	want(t, "a recovery code", tablet.do("POST", "/api/auth/mfa", map[string]string{"code": pk.RecoveryCodes[0]}, nil), http.StatusOK)

	laptop := app.client(t)
	wantSecondStep(t, login(laptop, "bo@kipitid.test"), "recovery", "passkey")
	id, cred = ceremony(t, laptop, "/api/auth/mfa/options", map[string]any{}, key.Get)
	want(t, "passkey as second factor", laptop.do("POST", "/api/auth/mfa", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusOK)

	want(t, "make Bo admin", admin.do("PUT", "/api/admin/users/"+bo.me().ID+"/groups/admin", nil, nil), http.StatusNoContent)
	want(t, "his passkey session acts at once", bo.do("GET", "/api/admin/users", nil, nil), http.StatusOK)
	app.clock.advance(15 * time.Minute)
	want(t, "later", laptop.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "step_up_required")
	id, cred = ceremony(t, laptop, "/api/me/mfa/options", map[string]any{}, key.Get)
	want(t, "step up with the passkey", laptop.do("POST", "/api/me/mfa", map[string]any{"ceremony": id, "credential": cred}, nil), http.StatusNoContent)
	want(t, "after", laptop.do("GET", "/api/admin/users", nil, nil), http.StatusOK)

	// The password alone, long after the second factor, can't change the factors: a stolen session would swap one in.
	want(t, "remove, long after", bo.do("DELETE", "/api/me/passkeys/"+pk.ID, map[string]string{"password": password}, nil),
		http.StatusForbidden, "step_up_required")
	want(t, "remove", laptop.do("DELETE", "/api/me/passkeys/"+pk.ID, map[string]string{"password": password}, nil), http.StatusNoContent)
	var mfa struct{ RecoveryCodes int }
	if want(t, "factors", laptop.do("GET", "/api/me/mfa", nil, &mfa), http.StatusOK); mfa.RecoveryCodes != 0 {
		t.Errorf("%d recovery codes with no second factor", mfa.RecoveryCodes)
	}
	id, cred = ceremony(t, app.client(t), "/api/auth/passkey/options", map[string]any{}, key.Get)
	want(t, "a removed passkey", app.client(t).do("POST", "/api/auth/passkey", map[string]any{"ceremony": id, "credential": cred}, nil),
		http.StatusBadRequest, "passkey_refused")
	want(t, "admin steps up", admin.do("POST", "/api/me/mfa", map[string]string{"code": app.code(admin)}, nil), http.StatusNoContent)
	evs := audit(t, admin)
	if !has(evs, "passkey_added", "bo@kipitid.test") || !has(evs, "passkey_removed", "bo@kipitid.test") || !has(evs, "step_up", "bo@kipitid.test") {
		t.Errorf("audit = %+v", evs)
	}
}

// Signing out at the second step ends the sign-in waiting there: its cookie, kept, finishes nothing.
func TestJourneySignOutAtSecondStep(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	b := app.client(t)
	wantSecondStep(t, login(b, "admin@kipitid.test"), "totp", "recovery")
	u, _ := url.Parse(app.url)
	kept := b.http.Jar.Cookies(u)
	want(t, "sign out", b.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	b.http.Jar.SetCookies(u, kept)
	app.clock.advance(step)
	want(t, "the kept cookie", b.do("POST", "/api/auth/mfa", map[string]string{"code": app.code(admin)}, nil),
		http.StatusUnauthorized, "sign_in_expired")
}
