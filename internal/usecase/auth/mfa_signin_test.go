package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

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
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, sess := e.enroll(t, token)
	e.clock.advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range maxFailures - 1 {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: "000000"})
		is(t, "wrong", err, ErrWrongCode)
	}
	ana, _, _ := e.svc.Authenticate(ctx, token)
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
	bo, token := e.member(t, admin, "bo@b.c", "Bo")
	e.addPasskey(t, token, "k1", "Phone")
	e.svc.opts.Passkeys = nil
	if step := e.secondStep(t, "bo@b.c"); !slices.Equal(step.Methods, []string{"recovery"}) {
		t.Errorf("a passkey, passkeys off: %v", step.Methods)
	}
	delete(e.repos.mfa.recovery, bo.ID) // used up
	_, _, err := e.svc.Login(ctx, "bo@b.c", pw, "")
	is(t, "a passkey alone, passkeys off", err, ErrNoSecondFactor)
}
