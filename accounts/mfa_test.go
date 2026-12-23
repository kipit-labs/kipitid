package accounts_test

import (
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// RFC 6238's SHA-1 test vectors, to 6 digits.
func TestTOTPCode(t *testing.T) {
	secret := accounts.TOTPEncoding.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := accounts.TOTPCode(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
	at := time.Unix(1111111109, 0)
	for _, c := range []struct {
		code string
		ok   bool
	}{{"081804", true}, {" 081 804 ", true}, {accounts.TOTPCode(secret, at.Add(-30*time.Second)), true}, {accounts.TOTPCode(secret, at.Add(30*time.Second)), true},
		{accounts.TOTPCode(secret, at.Add(time.Minute)), false}, {"81804", false}, {"", false}} {
		if _, got := accounts.TOTPMatch(secret, c.code, at); got != c.ok {
			t.Errorf("%q: %v, want %v", c.code, got, c.ok)
		}
	}
	if _, ok := accounts.TOTPMatch("not base32!", "123456", at); ok {
		t.Error("a broken secret matched")
	}
	if u := accounts.TOTPURI("kipitid", "ABC", "ana@b.c"); u != "otpauth://totp/kipitid:ana@b.c?issuer=kipitid&secret=ABC" {
		t.Errorf("uri = %s", u)
	}
}

func TestTOTPEnrollAndSignIn(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.BeginTOTP(ctx, ana, accounts.Session{}, "wrong password")
	is(t, "wrong password", err, accounts.ErrWrongPassword)
	setup, err := e.svc.BeginTOTP(ctx, ana, accounts.Session{}, pw)
	if err != nil || len(setup.Secret) != 32 || !strings.HasPrefix(setup.URI, "otpauth://totp/kipitid:ana@b.c?") {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	_, sess, _ := e.svc.Authenticate(ctx, token)
	_, err = e.svc.EnableTOTP(ctx, ana, sess, "000000")
	is(t, "wrong first code", err, accounts.ErrWrongCode)
	codes, err := e.svc.EnableTOTP(ctx, ana, sess, accounts.TOTPCode(setup.Secret, e.clock.Now()))
	// 16 characters of 31 (about 80 bits), shown as xxxx-xxxx-xxxx-xxxx.
	if err != nil || len(codes) != accounts.RecoveryCodeCount || !regexp.MustCompile(`^([a-z2-9]{4}-){3}[a-z2-9]{4}$`).MatchString(codes[0]) {
		t.Fatalf("codes = %v, %v", codes, err)
	}
	// Turning it on is a second factor passed: this session can act as admin, should Ana become one.
	if u, sess, _ := e.svc.Authenticate(ctx, token); !u.MFA || sess.MFAAt == nil || !slices.Equal(sess.AMR, []string{"pwd", "otp", "mfa"}) {
		t.Fatalf("after enrolling: %+v %+v", u, sess)
	}
	ana, _, _ = e.svc.Authenticate(ctx, token)
	_, err = e.svc.BeginTOTP(ctx, ana, accounts.Session{}, pw)
	is(t, "twice", err, accounts.ErrTOTPOn)

	step := e.secondStep(t, "ana@b.c")
	if !hasKind(e.repos.Events(), accounts.AuditSignInPending, "") {
		t.Errorf("a right password waiting for the second factor isn't logged: %v", e.repos.Kinds())
	}
	if !slices.Equal(step.Methods, []string{"totp", "recovery"}) {
		t.Errorf("methods = %v", step.Methods)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(setup.Secret, e.clock.Now())})
	is(t, "the code that turned it on", err, accounts.ErrCodeUsed)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "123"})
	is(t, "wrong code", err, accounts.ErrWrongCode)
	_, _, err = e.svc.FinishSignIn(ctx, "forged", accounts.Proof{Code: accounts.TOTPCode(setup.Secret, e.clock.Now())})
	is(t, "another browser", err, accounts.ErrSignInExpired)
	e.clock.Advance(30 * time.Second)
	u, phone, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(setup.Secret, e.clock.Now())})
	if err != nil || u.ID != ana.ID {
		t.Fatal(err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, phone); !slices.Equal(sess.AMR, []string{"pwd", "otp", "mfa"}) || !sess.MFAAt.Equal(e.clock.Now()) {
		t.Errorf("session = %+v", sess)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "anything"})
	is(t, "the same sign-in twice", err, accounts.ErrSignInExpired)

	// A recovery code, as typed from paper, signs in once.
	step = e.secondStep(t, "ana@b.c")
	if _, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: " " + strings.ToUpper(codes[3]) + " "}); err != nil {
		t.Fatal(err)
	}
	step = e.secondStep(t, "ana@b.c")
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: codes[3]})
	is(t, "a used recovery code", err, accounts.ErrWrongCode)
	if st, _ := e.svc.MFAState(ctx, ana); !st.TOTP || st.RecoveryCodes != accounts.RecoveryCodeCount-1 || st.Passkeys == nil {
		t.Errorf("state = %+v", st)
	}
	for _, k := range []accounts.AuditKind{accounts.AuditTOTPEnabled, accounts.AuditRecoveryCodeUsed, accounts.AuditMFAFailed} {
		if !slices.Contains(e.repos.Kinds(), k) {
			t.Errorf("no %s in %v", k, e.repos.Kinds())
		}
	}
	if last := e.repos.Events()[len(e.repos.Events())-1]; last.Kind != accounts.AuditMFAFailed {
		t.Errorf("last event = %+v", last)
	}
	var signIn accounts.AuditEvent
	for _, ev := range e.repos.Events() {
		if ev.Kind == accounts.AuditSignIn {
			signIn = ev
		}
	}
	if signIn.Detail != "pwd otp mfa" {
		t.Errorf("sign-in = %+v", signIn)
	}
}

func TestDisableTOTP(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "wrong code", e.svc.DisableTOTP(ctx, ana, sess, "", "000000"), accounts.ErrWrongCode)
	is(t, "wrong password", e.svc.DisableTOTP(ctx, ana, sess, "nope", ""), accounts.ErrWrongPassword)
	e.clock.Advance(accounts.AdminMFAWindow)
	_, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "the password, long after the second factor", e.svc.DisableTOTP(ctx, ana, sess, pw, ""), accounts.ErrStepUpRequired)
	if err := e.svc.DisableTOTP(ctx, ana, sess, "", accounts.TOTPCode(secret, e.clock.Now())); err != nil {
		t.Fatal(err)
	}
	ana, _, _ = e.svc.Authenticate(ctx, token)
	if ana.MFA || ana.TOTPSecret != "" {
		t.Fatalf("still on: %+v", ana)
	}
	is(t, "off already", e.svc.DisableTOTP(ctx, ana, sess, pw, ""), accounts.ErrTOTPOff)
	if _, _, err := e.svc.Login(ctx, "ana@b.c", pw, ""); err != nil {
		t.Errorf("the password alone signs in again: %v", err)
	}
	e.enroll(t, token)
	ana, sess, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.DisableTOTP(ctx, ana, sess, pw, ""); err != nil {
		t.Errorf("with the password: %v", err)
	}
	if !slices.Contains(e.repos.Kinds(), accounts.AuditTOTPDisabled) {
		t.Errorf("audit = %v", e.repos.Kinds())
	}
}

func TestTOTPSetupExpires(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, sess, _ := e.svc.Authenticate(ctx, token)
	setup, _ := e.svc.BeginTOTP(ctx, ana, sess, pw)
	e.clock.Advance(accounts.TOTPSetupTTL)
	_, err := e.svc.EnableTOTP(ctx, ana, sess, accounts.TOTPCode(setup.Secret, e.clock.Now()))
	is(t, "expired", err, accounts.ErrTOTPSetupExpired)
	setup, _ = e.svc.BeginTOTP(ctx, ana, sess, pw)
	e.repos.Fail["SetTOTP"] = true
	_, err = e.svc.EnableTOTP(ctx, ana, sess, accounts.TOTPCode(setup.Secret, e.clock.Now()))
	is(t, "storage down", err, accountstest.ErrStorage)
}

// With AdminMFAOptional an admin without a second factor acts as admin; once they have one it is asked for as ever.
func TestAdminMFAOptional(t *testing.T) {
	var logs strings.Builder
	e := newEnv(t, false, accounts.Options[user]{AdminMFAOptional: true, Log: slog.New(slog.NewTextHandler(&logs, nil))})
	if !strings.Contains(logs.String(), "admins need no second factor here") {
		t.Errorf("log %q", logs.String())
	}
	e.admin(t)
	admin, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "login", err, nil)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "a member", e.svc.AdminAccess(ana, accounts.Session{}), accounts.ErrNotAdmin)
	if st, err := e.svc.State(ctx, anaToken); err != nil || st.AdminMFAOptional {
		t.Errorf("a member hears of it: %+v, %v", st, err)
	}
	_, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "no second factor", e.svc.AdminAccess(admin, sess), nil)
	if st, err := e.svc.State(ctx, token); err != nil || st.AdminAccess != "" || !st.AdminMFAOptional {
		t.Errorf("state %+v, %v", st, err)
	}
	e.enroll(t, token)
	admin, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "just enrolled", e.svc.AdminAccess(admin, sess), nil)
	is(t, "a password session of one with a second factor", e.svc.AdminAccess(admin, accounts.Session{}), accounts.ErrStepUpRequired)
	e.clock.Advance(accounts.AdminMFAWindow)
	admin, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "stale", e.svc.AdminAccess(admin, sess), accounts.ErrStepUpRequired)
}

// Admin actions need a second factor set up, passed by the session within AdminMFAWindow; a step-up passes it again.
func TestAdminAccessAndStepUp(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	e.admin(t)
	admin, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "a member", e.svc.AdminAccess(ana, sess), accounts.ErrNotAdmin)
	is(t, "no second factor", e.svc.AdminAccess(admin, sess), accounts.ErrMFASetupRequired)
	secret, _, sess := e.enroll(t, token)
	admin, _, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.AdminAccess(admin, sess); err != nil {
		t.Fatalf("just enrolled: %v", err)
	}
	e.clock.Advance(accounts.AdminMFAWindow)
	_, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "stale", e.svc.AdminAccess(admin, sess), accounts.ErrStepUpRequired)
	is(t, "a password session", e.svc.AdminAccess(admin, accounts.Session{}), accounts.ErrStepUpRequired)

	is(t, "wrong code", e.svc.StepUp(ctx, admin, sess, accounts.Proof{Code: "000000"}), accounts.ErrWrongCode)
	if err := e.svc.StepUp(ctx, admin, sess, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())}); err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.AdminAccess(admin, sess); err != nil || !sess.MFAAt.Equal(e.clock.Now()) {
		t.Errorf("after a step-up: %v %+v", err, sess)
	}
	if !slices.Contains(e.repos.Kinds(), accounts.AuditStepUp) {
		t.Errorf("audit = %v", e.repos.Kinds())
	}
	_, err = e.svc.StepUpOptions(ctx, admin)
	is(t, "passkeys off", err, accounts.ErrPasskeysOff)
}

// Ceremonies live in memory, capped: anyone can start a passkey sign-in.
func TestExpiring(t *testing.T) {
	c := accountstest.NewClock()
	m := accounts.NewExpiring(c.Now)
	m.Put("a", 1, c.Now().Add(time.Minute))
	if v, ok := m.Peek("a"); !ok || v != 1 {
		t.Fatal("peek")
	}
	c.Advance(time.Minute)
	if _, ok := m.Peek("a"); ok {
		t.Error("expired entry peeked")
	}
	// Full, expired entries go first, then the ones that expire first.
	m.Put("gone", -1, c.Now().Add(time.Second))
	c.Advance(time.Second)
	for i := range accounts.MaxExpiring + 5 {
		m.Put(fmt.Sprint(i), i, c.Now().Add(time.Minute+time.Duration(i)*time.Millisecond))
	}
	if m.Len() > accounts.MaxExpiring {
		t.Errorf("%d entries", m.Len())
	}
	for key, want := range map[string]bool{"gone": false, "0": false, "4": false, "5": true, fmt.Sprint(accounts.MaxExpiring + 4): true} {
		if _, ok := m.Peek(key); ok != want {
			t.Errorf("%s kept: %v", key, ok)
		}
	}
	m.Drop(func(v int) bool { return v == 7 })
	if _, ok := m.Peek("7"); ok {
		t.Error("dropped entry kept")
	}
}
