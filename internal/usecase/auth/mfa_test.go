package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// RFC 6238's SHA-1 test vectors, to 6 digits.
func TestTOTPCode(t *testing.T) {
	secret := totpEncoding.EncodeToString([]byte("12345678901234567890"))
	for unix, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := TOTPCode(secret, time.Unix(unix, 0)); got != want {
			t.Errorf("at %d: %s, want %s", unix, got, want)
		}
	}
	at := time.Unix(1111111109, 0)
	for _, c := range []struct {
		code string
		ok   bool
	}{{"081804", true}, {" 081 804 ", true}, {TOTPCode(secret, at.Add(-30*time.Second)), true}, {TOTPCode(secret, at.Add(30*time.Second)), true},
		{TOTPCode(secret, at.Add(time.Minute)), false}, {"81804", false}, {"", false}} {
		if _, got := totpMatch(secret, c.code, at); got != c.ok {
			t.Errorf("%q: %v, want %v", c.code, got, c.ok)
		}
	}
	if _, ok := totpMatch("not base32!", "123456", at); ok {
		t.Error("a broken secret matched")
	}
	if u := totpURI("ABC", "ana@b.c"); u != "otpauth://totp/kipitid:ana@b.c?issuer=kipitid&secret=ABC" {
		t.Errorf("uri = %s", u)
	}
}

// enroll turns TOTP on for the account of token and returns its secret, the recovery codes and the session.
func (e *env) enroll(t *testing.T, token string) (string, []string, domain.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := e.svc.BeginTOTP(ctx, u, sess, pw)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := e.svc.EnableTOTP(ctx, u, sess, TOTPCode(setup.Secret, e.clock.now()))
	if err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	return setup.Secret, codes, sess
}

// secondStep signs in with the password and returns the pending sign-in it asks to finish.
func (e *env) secondStep(t *testing.T, email string) *SecondStep {
	t.Helper()
	_, _, err := e.svc.Login(ctx, email, pw, "")
	var step *SecondStep
	if !errors.As(err, &step) || step.Token == "" {
		t.Fatalf("login: %v", err)
	}
	return step
}

func TestTOTPEnrollAndSignIn(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.BeginTOTP(ctx, ana, domain.Session{}, "wrong password")
	is(t, "wrong password", err, ErrWrongPassword)
	setup, err := e.svc.BeginTOTP(ctx, ana, domain.Session{}, pw)
	if err != nil || len(setup.Secret) != 32 || !strings.HasPrefix(setup.URI, "otpauth://totp/kipitid:ana@b.c?") {
		t.Fatalf("setup = %+v, %v", setup, err)
	}
	_, sess, _ := e.svc.Authenticate(ctx, token)
	_, err = e.svc.EnableTOTP(ctx, ana, sess, "000000")
	is(t, "wrong first code", err, ErrWrongCode)
	codes, err := e.svc.EnableTOTP(ctx, ana, sess, TOTPCode(setup.Secret, e.clock.now()))
	// 16 characters of 31 (about 80 bits), shown as xxxx-xxxx-xxxx-xxxx.
	if err != nil || len(codes) != recoveryCodeCount || !regexp.MustCompile(`^([a-z2-9]{4}-){3}[a-z2-9]{4}$`).MatchString(codes[0]) {
		t.Fatalf("codes = %v, %v", codes, err)
	}
	// Turning it on is a second factor passed: this session can act as admin, should Ana become one.
	if u, sess, _ := e.svc.Authenticate(ctx, token); !u.MFA || sess.MFAAt == nil || !slices.Equal(sess.AMR, []string{"pwd", "otp", "mfa"}) {
		t.Fatalf("after enrolling: %+v %+v", u, sess)
	}
	ana, _, _ = e.svc.Authenticate(ctx, token)
	_, err = e.svc.BeginTOTP(ctx, ana, domain.Session{}, pw)
	is(t, "twice", err, ErrTOTPOn)

	step := e.secondStep(t, "ana@b.c")
	if !hasKind(e.repos.audit, domain.AuditSignInPending, "") {
		t.Errorf("a right password waiting for the second factor isn't logged: %v", e.repos.kinds())
	}
	if !slices.Equal(step.Methods, []string{"totp", "recovery"}) {
		t.Errorf("methods = %v", step.Methods)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(setup.Secret, e.clock.now())})
	is(t, "the code that turned it on", err, ErrCodeUsed)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "123"})
	is(t, "wrong code", err, ErrWrongCode)
	_, _, err = e.svc.FinishSignIn(ctx, "forged", Proof{Code: TOTPCode(setup.Secret, e.clock.now())})
	is(t, "another browser", err, ErrSignInExpired)
	e.clock.advance(30 * time.Second)
	u, phone, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(setup.Secret, e.clock.now())})
	if err != nil || u.ID != ana.ID {
		t.Fatal(err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, phone); !slices.Equal(sess.AMR, []string{"pwd", "otp", "mfa"}) || !sess.MFAAt.Equal(e.clock.now()) {
		t.Errorf("session = %+v", sess)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "anything"})
	is(t, "the same sign-in twice", err, ErrSignInExpired)

	// A recovery code, as typed from paper, signs in once.
	step = e.secondStep(t, "ana@b.c")
	if _, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: " " + strings.ToUpper(codes[3]) + " "}); err != nil {
		t.Fatal(err)
	}
	step = e.secondStep(t, "ana@b.c")
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: codes[3]})
	is(t, "a used recovery code", err, ErrWrongCode)
	if st, _ := e.svc.MFAState(ctx, ana); !st.TOTP || st.RecoveryCodes != recoveryCodeCount-1 || st.Passkeys == nil {
		t.Errorf("state = %+v", st)
	}
	for _, k := range []domain.AuditKind{domain.AuditTOTPEnabled, domain.AuditRecoveryCodeUsed, domain.AuditMFAFailed} {
		if !slices.Contains(e.repos.kinds(), k) {
			t.Errorf("no %s in %v", k, e.repos.kinds())
		}
	}
	if last := e.repos.audit[len(e.repos.audit)-1]; last.Kind != domain.AuditMFAFailed {
		t.Errorf("last event = %+v", last)
	}
	var signIn domain.AuditEvent
	for _, ev := range e.repos.audit {
		if ev.Kind == domain.AuditSignIn {
			signIn = ev
		}
	}
	if signIn.Detail != "pwd otp mfa" {
		t.Errorf("sign-in = %+v", signIn)
	}
}

// Wrong codes lock the second factor as wrong passwords lock the first; a pending sign-in expires; a ban between the
// two steps holds.
func TestSecondStepLimits(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range maxFailures {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
		is(t, "wrong", err, ErrWrongCode)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "locked, the right code too", err, ErrMFALocked)
	e.clock.advance(lockWindow)
	step = e.secondStep(t, "ana@b.c")
	e.clock.advance(SecondStepTTL)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "expired", err, ErrSignInExpired)
	if e.svc.PendingMethods(ctx, step.Token) != nil {
		t.Error("an expired sign-in has methods")
	}

	step = e.secondStep(t, "ana@b.c")
	if m := e.svc.PendingMethods(ctx, step.Token); !slices.Equal(m, []string{"totp", "recovery"}) {
		t.Errorf("pending methods = %v", m)
	}
	e.repos.fail["Failures"] = true
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "1"})
	is(t, "storage down", err, errStorage)
	e.repos.fail["Failures"] = false

	ana, _ := e.svc.repos.GetUserByEmail(ctx, "ana@b.c")
	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "banned meanwhile", err, ErrBanned)
}

// A reset link proves the email, not the second factor.
func TestResetPasswordAsksTheSecondFactor(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	link, _, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.clock.advance(30 * time.Second)
	_, session, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password")
	var step *SecondStep
	if !errors.As(err, &step) || session != "" {
		t.Fatalf("reset: %q, %v", session, err)
	}
	// Until the second step passes, nothing changed: the old password, the sessions, the wrong-code count.
	if _, _, err := e.svc.Login(ctx, "ana@b.c", "a new password", ""); !errors.Is(err, ErrWrongCredentials) {
		t.Errorf("the new password before the second step: %v", err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("the sessions before the second step: %v", err)
	}
	if slices.Contains(e.repos.kinds(), domain.AuditPasswordReset) {
		t.Error("reset audited before the second step")
	}
	_, session, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	if err != nil || session == "" {
		t.Fatalf("second step: %q, %v", session, err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err == nil {
		t.Error("the other sessions outlived the reset")
	}
	if !errors.As(e.loginErr("a new password"), &step) || !errors.Is(e.loginErr(pw), ErrWrongCredentials) {
		t.Error("the new password isn't set")
	}
	if k := e.repos.kinds(); !slices.Contains(k, domain.AuditPasswordReset) {
		t.Errorf("audit = %v", k)
	}
}

func (e *env) loginErr(password string) error {
	_, _, err := e.svc.Login(ctx, "ana@b.c", password, "")
	return err
}

// Neither a password reset nor a change clears the wrong codes: whoever has the password can't buy more guesses.
func TestPasswordKeepsWrongCodes(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, sess := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range maxFailures - 1 {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
		is(t, "wrong", err, ErrWrongCode)
	}
	ana, _, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.ChangePassword(ctx, ana, sess, pw, pw); err != nil {
		t.Fatal(err)
	}
	e.repos.audit = append(e.repos.audit, domain.AuditEvent{Kind: domain.AuditPasswordReset, Email: "ana@b.c", At: e.clock.now()})
	step = e.secondStep(t, "ana@b.c")
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
	is(t, "the last wrong one", err, ErrWrongCode)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "locked", err, ErrMFALocked)
}

func TestDisableTOTP(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "wrong code", e.svc.DisableTOTP(ctx, ana, sess, "", "000000"), ErrWrongCode)
	is(t, "wrong password", e.svc.DisableTOTP(ctx, ana, sess, "nope", ""), ErrWrongPassword)
	e.clock.advance(AdminMFAWindow)
	_, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "the password, long after the second factor", e.svc.DisableTOTP(ctx, ana, sess, pw, ""), ErrStepUpRequired)
	if err := e.svc.DisableTOTP(ctx, ana, sess, "", TOTPCode(secret, e.clock.now())); err != nil {
		t.Fatal(err)
	}
	ana, _, _ = e.svc.Authenticate(ctx, token)
	if ana.MFA || ana.TOTPSecret != "" {
		t.Fatalf("still on: %+v", ana)
	}
	is(t, "off already", e.svc.DisableTOTP(ctx, ana, sess, pw, ""), ErrTOTPOff)
	if _, _, err := e.svc.Login(ctx, "ana@b.c", pw, ""); err != nil {
		t.Errorf("the password alone signs in again: %v", err)
	}
	e.enroll(t, token)
	ana, sess, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.DisableTOTP(ctx, ana, sess, pw, ""); err != nil {
		t.Errorf("with the password: %v", err)
	}
	if !slices.Contains(e.repos.kinds(), domain.AuditTOTPDisabled) {
		t.Errorf("audit = %v", e.repos.kinds())
	}
}

func TestTOTPSetupExpires(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, sess, _ := e.svc.Authenticate(ctx, token)
	setup, _ := e.svc.BeginTOTP(ctx, ana, sess, pw)
	e.clock.advance(totpSetupTTL)
	_, err := e.svc.EnableTOTP(ctx, ana, sess, TOTPCode(setup.Secret, e.clock.now()))
	is(t, "expired", err, ErrTOTPSetupExpired)
	setup, _ = e.svc.BeginTOTP(ctx, ana, sess, pw)
	e.repos.fail["SetTOTP"] = true
	_, err = e.svc.EnableTOTP(ctx, ana, sess, TOTPCode(setup.Secret, e.clock.now()))
	is(t, "storage down", err, errStorage)
}

// Admin actions need a second factor set up, passed by the session within AdminMFAWindow; a step-up passes it again.
func TestAdminAccessAndStepUp(t *testing.T) {
	e := newEnv(t, false, Options{})
	e.admin(t)
	admin, token, err := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "a member", e.svc.AdminAccess(ana, sess), ErrNotAdmin)
	is(t, "no second factor", e.svc.AdminAccess(admin, sess), ErrMFASetupRequired)
	secret, _, sess := e.enroll(t, token)
	admin, _, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.AdminAccess(admin, sess); err != nil {
		t.Fatalf("just enrolled: %v", err)
	}
	e.clock.advance(AdminMFAWindow)
	_, sess, _ = e.svc.Authenticate(ctx, token)
	is(t, "stale", e.svc.AdminAccess(admin, sess), ErrStepUpRequired)
	is(t, "a password session", e.svc.AdminAccess(admin, domain.Session{}), ErrStepUpRequired)

	is(t, "wrong code", e.svc.StepUp(ctx, admin, sess, Proof{Code: "000000"}), ErrWrongCode)
	if err := e.svc.StepUp(ctx, admin, sess, Proof{Code: TOTPCode(secret, e.clock.now())}); err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.AdminAccess(admin, sess); err != nil || !sess.MFAAt.Equal(e.clock.now()) {
		t.Errorf("after a step-up: %v %+v", err, sess)
	}
	if !slices.Contains(e.repos.kinds(), domain.AuditStepUp) {
		t.Errorf("audit = %v", e.repos.kinds())
	}
	_, err = e.svc.StepUpOptions(ctx, admin)
	is(t, "passkeys off", err, ErrPasskeysOff)
}

// Ceremonies live in memory, capped: anyone can start a passkey sign-in.
func TestExpiring(t *testing.T) {
	c := newClock()
	m := newExpiring[int](c.now)
	m.put("a", 1, c.now().Add(time.Minute))
	if v, ok := m.peek("a"); !ok || v != 1 {
		t.Fatal("peek")
	}
	c.advance(time.Minute)
	if _, ok := m.peek("a"); ok {
		t.Error("expired entry peeked")
	}
	// Full, the oldest go first.
	for i := range maxExpiring + 5 {
		m.put(fmt.Sprint(i), i, c.now().Add(time.Minute+time.Duration(i)*time.Millisecond))
	}
	if len(m.m) > maxExpiring {
		t.Errorf("%d entries", len(m.m))
	}
	for key, want := range map[string]bool{"0": false, "4": false, "5": true, fmt.Sprint(maxExpiring + 4): true} {
		if _, ok := m.peek(key); ok != want {
			t.Errorf("%s kept: %v", key, ok)
		}
	}
	m.drop(func(v int) bool { return v == 7 })
	if _, ok := m.peek("7"); ok {
		t.Error("dropped entry kept")
	}
}

// One sign-in waits for its second factor per account: a new one replaces it, so passwords can't fill the memory.
func TestOnePendingSignIn(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	first, second := e.secondStep(t, "ana@b.c"), e.secondStep(t, "ana@b.c")
	_, _, err := e.svc.FinishSignIn(ctx, first.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "replaced", err, ErrSignInExpired)
	if _, _, err := e.svc.FinishSignIn(ctx, second.Token, Proof{Code: TOTPCode(secret, e.clock.now())}); err != nil {
		t.Error(err)
	}
}

// blockingSecrets holds the first Open until release, once it said so on entered: a check of a code under way.
type blockingSecrets struct {
	fakeSecrets
	held             atomic.Bool
	entered, release chan struct{}
}

func (b *blockingSecrets) Open(sealed []byte) ([]byte, error) {
	if b.held.CompareAndSwap(false, true) {
		b.entered <- struct{}{}
		<-b.release
	}
	return b.fakeSecrets.Open(sealed)
}

// Concurrent codes can't all pass the lock before any is counted: a check under way counts as a failure until it ends.
func TestConcurrentCodes(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	held := &blockingSecrets{entered: make(chan struct{}), release: make(chan struct{})}
	e.svc.opts.Secrets = held
	step := e.secondStep(t, "ana@b.c")
	first := make(chan error)
	go func() {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
		first <- err
	}()
	<-held.entered
	for range maxFailures - 1 {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
		is(t, "wrong", err, ErrWrongCode)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.now())})
	is(t, "one more while the first runs", err, ErrMFALocked)
	close(held.release)
	is(t, "the first", <-first, ErrWrongCode)
}

// Wrong codes lock the second step per network, so whoever has the password can't lock the owner out from elsewhere;
// emailFailures from anywhere lock it for every browser but the account's known devices.
func TestSecondStepLockPerNetwork(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	from := func(ip string) context.Context { return domain.WithClient(context.Background(), domain.Client{IP: ip}) }
	finish := func(ctx context.Context, step *SecondStep, p Proof) error {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, p)
		return err
	}
	e.clock.advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range maxFailures {
		is(t, "wrong", finish(ctx, step, Proof{Code: "000000"}), ErrWrongCode)
	}
	right := func() Proof { return Proof{Code: TOTPCode(secret, e.clock.now())} }
	is(t, "locked here", finish(ctx, step, right()), ErrMFALocked)
	if err := finish(from("198.51.100.7"), step, right()); err != nil {
		t.Fatalf("from another network: %v", err)
	}

	e.clock.advance(30 * time.Second)
	step = e.secondStep(t, "ana@b.c")
	for i := range emailFailures {
		is(t, "spread wrong", finish(from(fmt.Sprintf("203.0.113.%d", i/maxFailures)), step, Proof{Code: "000000"}), ErrWrongCode)
	}
	is(t, "locked everywhere", finish(from("192.0.2.200"), step, right()), ErrMFALocked)
	p := right()
	p.Device = e.svc.DeviceToken(ana.ID)
	if err := finish(from("192.0.2.200"), step, p); err != nil {
		t.Errorf("from a known device: %v", err)
	}
}

// A sign-in waiting for its second factor ends with a new password, and when its browser signs out.
func TestPendingSignInEnds(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, sess := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	code := Proof{Code: TOTPCode(secret, e.clock.now())}
	step := e.secondStep(t, "ana@b.c")
	ana, _, _ := e.svc.Authenticate(ctx, token)
	if err := e.svc.ChangePassword(ctx, ana, sess, pw, pw); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, code)
	is(t, "after a password change", err, ErrSignInExpired)
	step = e.secondStep(t, "ana@b.c")
	e.svc.ForgetSignIn(step.Token)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, code)
	is(t, "signed out", err, ErrSignInExpired)
}

// The second step offers what can finish it: recovery codes while some are left, even when the app's codes can't be
// checked; with nothing left that works, the sign-in says so rather than wait for nothing.
func TestSecondStepMethods(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, token)
	e.svc.opts.Secrets = nil
	if step := e.secondStep(t, "ana@b.c"); !slices.Equal(step.Methods, []string{"recovery"}) {
		t.Errorf("without the key: %v", step.Methods)
	}
	_, token = e.member(t, admin, "bo@b.c", "Bo")
	e.addPasskey(t, token, "k1", "Phone")
	e.svc.opts.Passkeys = nil
	_, _, err := e.svc.Login(ctx, "bo@b.c", pw, "")
	is(t, "a passkey alone, passkeys off", err, ErrNoSecondFactor)
}
