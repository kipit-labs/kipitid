package auth

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// mfaUsers is Ana with an authenticator app and the passkey k1, signed in, and Bo with neither.
type mfaUsers struct {
	e       *env
	ana, bo domain.User
	sess    domain.Session
	secret  string
	codes   []string
}

func newMFAUsers(t *testing.T) mfaUsers {
	t.Helper()
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	e.addPasskey(t, token, "k1", "Phone")
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	setup, _ := e.svc.BeginTOTP(ctx, ana, sess, pw)
	codes, err := e.svc.EnableTOTP(ctx, ana, sess, TOTPCode(setup.Secret, e.clock.now()))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.advance(30 * time.Second)
	ana, sess, _ = e.svc.Authenticate(ctx, token)
	return mfaUsers{e: e, ana: ana, bo: bo, sess: sess, secret: setup.Secret, codes: codes}
}

func (m mfaUsers) code() Proof { return Proof{Code: TOTPCode(m.secret, m.e.clock.now())} }

// A storage failure anywhere in the second factors comes back as is, never as a pass. Each case gets ready (what
// must still work), then the named method fails.
func TestMFAStorageFailures(t *testing.T) {
	finish := func(t *testing.T, m mfaUsers, p Proof) error {
		_, _, err := m.e.svc.FinishSignIn(ctx, m.e.secondStep(t, "ana@b.c").Token, p)
		return err
	}
	register := func(_ *testing.T, m mfaUsers) func() error {
		c, _ := m.e.svc.PasskeyOptions(ctx, m.ana, m.sess, pw)
		return func() error {
			_, err := m.e.svc.AddPasskey(ctx, m.ana, m.sess, c.ID, "Key", answer(c.Options, "k2", m.ana.ID))
			return err
		}
	}
	passkey := func(_ *testing.T, m mfaUsers) func() error {
		c, _ := m.e.svc.SignInOptions()
		return func() error {
			_, _, err := m.e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "k1", m.ana.ID))
			return err
		}
	}
	for _, c := range []struct {
		name, fail string
		ready      func(t *testing.T, m mfaUsers) func() error
	}{
		{"code", "UseTOTPStep", func(t *testing.T, m mfaUsers) func() error { return func() error { return finish(t, m, m.code()) } }},
		{"recovery code", "UseRecoveryCode", func(t *testing.T, m mfaUsers) func() error {
			return func() error { return finish(t, m, Proof{Code: m.codes[0]}) }
		}},
		{"user of the waiting sign-in", "GetUser", func(t *testing.T, m mfaUsers) func() error {
			step := m.e.secondStep(t, "ana@b.c")
			return func() error { _, _, err := m.e.svc.FinishSignIn(ctx, step.Token, m.code()); return err }
		}},
		{"session after the second step", "CreateSession", func(t *testing.T, m mfaUsers) func() error {
			step := m.e.secondStep(t, "ana@b.c")
			return func() error { _, _, err := m.e.svc.FinishSignIn(ctx, step.Token, m.code()); return err }
		}},
		{"step-up", "SetSessionMFA", func(_ *testing.T, m mfaUsers) func() error {
			return func() error { return m.e.svc.StepUp(ctx, m.ana, m.sess, m.code()) }
		}},
		{"state", "CountRecoveryCodes", func(_ *testing.T, m mfaUsers) func() error {
			return func() error { _, err := m.e.svc.MFAState(ctx, m.ana); return err }
		}},
		{"first code's step", "UseTOTPStep", func(_ *testing.T, m mfaUsers) func() error {
			setup, _ := m.e.svc.BeginTOTP(ctx, m.bo, domain.Session{}, pw)
			return func() error {
				_, err := m.e.svc.EnableTOTP(ctx, m.bo, domain.Session{}, TOTPCode(setup.Secret, m.e.clock.now()))
				return err
			}
		}},
		{"turning the app off", "SetTOTP", func(_ *testing.T, m mfaUsers) func() error {
			return func() error { return m.e.svc.DisableTOTP(ctx, m.ana, m.sess, pw, "") }
		}},
		{"passkeys for the options", "ListPasskeys", func(_ *testing.T, m mfaUsers) func() error {
			return func() error { _, err := m.e.svc.PasskeyOptions(ctx, m.ana, m.sess, pw); return err }
		}},
		{"passkeys when adding", "ListPasskeys", register},
		{"saving the passkey", "CreatePasskey", register},
		{"passkeys of the second step", "ListPasskeys", func(t *testing.T, m mfaUsers) func() error {
			step := m.e.secondStep(t, "ana@b.c")
			c, _ := m.e.svc.SecondStepOptions(ctx, step.Token)
			return func() error {
				_, _, err := m.e.svc.FinishSignIn(ctx, step.Token, Proof{Ceremony: c.ID, Credential: answer(c.Options, "k1", m.ana.ID)})
				return err
			}
		}},
		{"user of the passkey", "GetUser", passkey},
		{"session after the passkey", "CreateSession", passkey},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := newMFAUsers(t)
			do := c.ready(t, m)
			m.e.repos.fail = map[string]bool{c.fail: true}
			is(t, c.name, do(), errStorage)
		})
	}
}

// A code needs an authenticator app: an account with passkeys alone has no code to pass.
func TestCodeWithoutApp(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	e.addPasskey(t, token, "k1", "Phone")
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "step-up with a code", e.svc.StepUp(ctx, ana, sess, Proof{Code: "123456"}), ErrWrongCode)
	if step := e.secondStep(t, "ana@b.c"); step.Error() == "" {
		t.Error("a second step says nothing")
	}
}

// otherKey opens nothing: KIPITID_SECRET_KEY changed or lost.
type otherKey struct{ fakeSecrets }

func (otherKey) Open([]byte) ([]byte, error) { return nil, errors.New("wrong key") }

// The authenticator app's secret is stored sealed, and needs the key: none, no app; a key that doesn't open it, no
// code passes, while recovery codes still do.
func TestTOTPSecretSealed(t *testing.T) {
	m := newMFAUsers(t)
	stored, _ := m.e.repos.GetUser(ctx, m.ana.ID)
	if sealed, err := base64.StdEncoding.DecodeString(stored.TOTPSecret); err != nil || string(sealed) != "sealed:"+m.secret {
		t.Fatalf("stored secret = %q, %v", stored.TOTPSecret, err)
	}

	m.e.svc.opts.Secrets = otherKey{}
	_, _, err := m.e.svc.FinishSignIn(ctx, m.e.secondStep(t, "ana@b.c").Token, m.code())
	is(t, "a code under another key", err, ErrWrongCode)
	if _, _, err := m.e.svc.FinishSignIn(ctx, m.e.secondStep(t, "ana@b.c").Token, Proof{Code: m.codes[0]}); err != nil {
		t.Errorf("a recovery code under another key: %v", err)
	}

	m.e.svc.opts.Secrets = nil
	_, err = m.e.svc.BeginTOTP(ctx, m.bo, domain.Session{}, pw)
	is(t, "no key", err, ErrTOTPNeedsKey)
	_, _, err = m.e.svc.FinishSignIn(ctx, m.e.secondStep(t, "ana@b.c").Token, m.code())
	is(t, "a code without the key", err, ErrWrongCode)
}
