package accounts_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// Wrong codes lock the second factor as wrong passwords lock the first; a pending sign-in expires; a ban between the
// two steps holds.
func TestSecondStepLimits(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range accounts.MaxFailures {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "000000"})
		is(t, "wrong", err, accounts.ErrWrongCode)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "locked, the right code too", err, accounts.ErrMFALocked)
	e.clock.Advance(accounts.LockWindow)
	step = e.secondStep(t, "ana@b.c")
	e.clock.Advance(accounts.SecondStepTTL)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "expired", err, accounts.ErrSignInExpired)
	if e.svc.PendingMethods(ctx, step.Token) != nil {
		t.Error("an expired sign-in has methods")
	}

	step = e.secondStep(t, "ana@b.c")
	if m := e.svc.PendingMethods(ctx, step.Token); !slices.Equal(m, []string{"totp", "recovery"}) {
		t.Errorf("pending methods = %v", m)
	}
	e.repos.Fail["Failures"] = true
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "1"})
	is(t, "storage down", err, accountstest.ErrStorage)
	e.repos.Fail["Failures"] = false

	ana, _ := e.repos.GetUserByEmail(ctx, "ana@b.c")
	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "banned meanwhile", err, accounts.ErrBanned)
}

// A reset link proves the email, not the second factor.
func TestResetPasswordAsksTheSecondFactor(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	link, _, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(30 * time.Second)
	_, session, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "a new password", "")
	var step *accounts.SecondStep
	if !errors.As(err, &step) || session != "" {
		t.Fatalf("reset: %q, %v", session, err)
	}
	// Until the second step passes, nothing changed: the old password, the sessions, the wrong-code count.
	if _, _, err := e.svc.Login(ctx, "ana@b.c", "a new password", ""); !errors.Is(err, accounts.ErrWrongCredentials) {
		t.Errorf("the new password before the second step: %v", err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("the sessions before the second step: %v", err)
	}
	if slices.Contains(e.repos.Kinds(), accounts.AuditPasswordReset) {
		t.Error("reset audited before the second step")
	}
	_, session, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	if err != nil || session == "" {
		t.Fatalf("second step: %q, %v", session, err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err == nil {
		t.Error("the other sessions outlived the reset")
	}
	if !errors.As(e.loginErr("a new password"), &step) || !errors.Is(e.loginErr(pw), accounts.ErrWrongCredentials) {
		t.Error("the new password isn't set")
	}
	if k := e.repos.Kinds(); !slices.Contains(k, accounts.AuditPasswordReset) {
		t.Errorf("audit = %v", k)
	}
}

func (e *env) loginErr(password string) error {
	_, _, err := e.svc.Login(ctx, "ana@b.c", password, "")
	return err
}

// Neither a password reset nor a change clears the wrong codes: whoever has the password can't buy more guesses.
func TestPasswordKeepsWrongCodes(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, sess := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range accounts.MaxFailures - 1 {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "000000"})
		is(t, "wrong", err, accounts.ErrWrongCode)
	}
	ana, _, _ := e.svc.Authenticate(ctx, token)
	if err := e.svc.ChangePassword(ctx, ana, sess, pw, pw); err != nil {
		t.Fatal(err)
	}
	_ = e.repos.Record(ctx, accounts.AuditEvent{Kind: accounts.AuditPasswordReset, Email: "ana@b.c", At: e.clock.Now()})
	step = e.secondStep(t, "ana@b.c")
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "000000"})
	is(t, "the last wrong one", err, accounts.ErrWrongCode)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "locked", err, accounts.ErrMFALocked)
}

// One sign-in waits for its second factor per account: a new one replaces it, so passwords can't fill the memory.
func TestOnePendingSignIn(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	first, second := e.secondStep(t, "ana@b.c"), e.secondStep(t, "ana@b.c")
	_, _, err := e.svc.FinishSignIn(ctx, first.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "replaced", err, accounts.ErrSignInExpired)
	if _, _, err := e.svc.FinishSignIn(ctx, second.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())}); err != nil {
		t.Error(err)
	}
}

// blockingSecrets holds the first Open until release, once it said so on entered: a check of a code under way.
type blockingSecrets struct {
	accountstest.Secrets
	held             atomic.Bool
	entered, release chan struct{}
}

func (b *blockingSecrets) Open(sealed []byte) ([]byte, error) {
	if b.held.CompareAndSwap(false, true) {
		b.entered <- struct{}{}
		<-b.release
	}
	return b.Secrets.Open(sealed)
}

// Concurrent codes can't all pass the lock before any is counted: a check under way counts as a failure until it ends.
func TestConcurrentCodes(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	held := &blockingSecrets{entered: make(chan struct{}), release: make(chan struct{})}
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = held })
	step := e.secondStep(t, "ana@b.c")
	first := make(chan error)
	go func() {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "000000"})
		first <- err
	}()
	<-held.entered
	for range accounts.MaxFailures - 1 {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: "000000"})
		is(t, "wrong", err, accounts.ErrWrongCode)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "one more while the first runs", err, accounts.ErrMFALocked)
	close(held.release)
	is(t, "the first", <-first, accounts.ErrWrongCode)
}

// Wrong codes lock the second step per network, so whoever has the password can't lock the owner out from elsewhere;
// EmailFailures from anywhere lock it for every browser but the account's known devices.
func TestSecondStepLockPerNetwork(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	from := func(ip string) context.Context {
		return accounts.WithClient(context.Background(), accounts.Client{IP: ip})
	}
	finish := func(ctx context.Context, step *accounts.SecondStep, p accounts.Proof) error {
		_, _, err := e.svc.FinishSignIn(ctx, step.Token, p)
		return err
	}
	e.clock.Advance(30 * time.Second)
	step := e.secondStep(t, "ana@b.c")
	for range accounts.MaxFailures {
		is(t, "wrong", finish(ctx, step, accounts.Proof{Code: "000000"}), accounts.ErrWrongCode)
	}
	right := func() accounts.Proof { return accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())} }
	is(t, "locked here", finish(ctx, step, right()), accounts.ErrMFALocked)
	if err := finish(from("198.51.100.7"), step, right()); err != nil {
		t.Fatalf("from another network: %v", err)
	}

	e.clock.Advance(30 * time.Second)
	step = e.secondStep(t, "ana@b.c")
	for i := range accounts.EmailFailures {
		is(t, "spread wrong", finish(from(fmt.Sprintf("203.0.113.%d", i/accounts.MaxFailures)), step, accounts.Proof{Code: "000000"}), accounts.ErrWrongCode)
	}
	is(t, "locked everywhere", finish(from("192.0.2.200"), step, right()), accounts.ErrMFALocked)
	p := right()
	p.Device = e.svc.DeviceToken(ana.ID)
	if err := finish(from("192.0.2.200"), step, p); err != nil {
		t.Errorf("from a known device: %v", err)
	}
}

// A sign-in waiting for its second factor ends with a new password, and when its browser signs out.
func TestPendingSignInEnds(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, sess := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	code := accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())}
	step := e.secondStep(t, "ana@b.c")
	ana, _, _ := e.svc.Authenticate(ctx, token)
	if err := e.svc.ChangePassword(ctx, ana, sess, pw, pw); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, code)
	is(t, "after a password change", err, accounts.ErrSignInExpired)
	step = e.secondStep(t, "ana@b.c")
	e.svc.ForgetSignIn(step.Token)
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, code)
	is(t, "signed out", err, accounts.ErrSignInExpired)
}

// The second step offers what can finish it: recovery codes while some are left, even when the app's codes can't be
// checked; with nothing left that works, the sign-in says so rather than wait for nothing.
func TestSecondStepMethods(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	e.enroll(t, token)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = nil })
	if step := e.secondStep(t, "ana@b.c"); !slices.Equal(step.Methods, []string{"recovery"}) {
		t.Errorf("without the key: %v", step.Methods)
	}
	bo, token := e.member(t, admin, "bo@b.c", "Bo")
	e.addPasskey(t, token, "k1", "Phone")
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Passkeys = nil })
	if step := e.secondStep(t, "bo@b.c"); !slices.Equal(step.Methods, []string{"recovery"}) {
		t.Errorf("a passkey, passkeys off: %v", step.Methods)
	}
	e.repos.UseUpRecoveryCodes(bo.ID)
	_, _, err := e.svc.Login(ctx, "bo@b.c", pw, "")
	is(t, "a passkey alone, passkeys off", err, accounts.ErrNoSecondFactor)
}
