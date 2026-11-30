package auth

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// addPasskey registers passkey credential id for the account of token.
func (e *env) addPasskey(t *testing.T, token, id, name string) NewPasskey {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.PasskeyOptions(ctx, u, sess, pw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.AddPasskey(ctx, u, sess, c.ID, name, answer(c.Options, id, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPasskeys(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.PasskeyOptions(ctx, ana, domain.Session{}, "wrong password")
	is(t, "wrong password", err, ErrWrongPassword)
	_, sess, _ := e.svc.Authenticate(ctx, token)
	c, _ := e.svc.PasskeyOptions(ctx, ana, sess, pw)
	for name, bad := range map[string]struct {
		ceremony, name string
		answer         []byte
		want           error
	}{
		"no name":            {c.ID, " ", answer(c.Options, "k1", ana.ID), ErrPasskeyName},
		"a long name":        {c.ID, strings.Repeat("é", maxPasskeyName+1), answer(c.Options, "k1", ana.ID), ErrPasskeyName},
		"an unknown session": {"nope", "Phone", answer(c.Options, "k1", ana.ID), ErrPasskeyRefused},
	} {
		_, err := e.svc.AddPasskey(ctx, ana, sess, bad.ceremony, bad.name, bad.answer)
		is(t, name, err, bad.want)
	}
	_, err = e.svc.AddPasskey(ctx, ana, sess, c.ID, "Phone", []byte(`{"challenge":"stolen"}`))
	is(t, "a wrong answer", err, ErrPasskeyRefused)
	_, err = e.svc.AddPasskey(ctx, ana, sess, c.ID, "Phone", answer(c.Options, "k1", ana.ID))
	is(t, "a ceremony is used once", err, ErrPasskeyRefused)

	p := e.addPasskey(t, token, "k1", " Phone ")
	if p.Name != "Phone" || p.UserID != ana.ID {
		t.Fatalf("passkey = %+v", p)
	}
	if u, sess, _ := e.svc.Authenticate(ctx, token); !u.MFA || sess.MFAAt == nil || !slices.Equal(sess.AMR, []string{"pwd", "hwk", "mfa"}) {
		t.Errorf("after adding it: %+v %+v", u, sess)
	}
	c, _ = e.svc.PasskeyOptions(ctx, ana, sess, pw)
	_, err = e.svc.AddPasskey(ctx, ana, sess, c.ID, "Again", answer(c.Options, "k1", ana.ID))
	is(t, "registered twice", err, ErrPasskeyExists)

	is(t, "rename, no name", e.svc.RenamePasskey(ctx, ana, sess, p.ID, ""), ErrPasskeyName)
	if err := e.svc.RenamePasskey(ctx, ana, sess, p.ID, "Pixel"); err != nil {
		t.Fatal(err)
	}
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "another's", e.svc.RenamePasskey(ctx, bo, domain.Session{}, p.ID, "Mine"), domain.ErrNotFound)
	if st, _ := e.svc.MFAState(ctx, ana); len(st.Passkeys) != 1 || st.Passkeys[0].Name != "Pixel" || st.TOTP {
		t.Errorf("state = %+v", st)
	}
	is(t, "delete, wrong password", e.svc.DeletePasskey(ctx, ana, sess, p.ID, "nope"), ErrWrongPassword)
	is(t, "delete another's", e.svc.DeletePasskey(ctx, bo, domain.Session{}, p.ID, pw), domain.ErrNotFound)
	if err := e.svc.DeletePasskey(ctx, ana, sess, p.ID, pw); err != nil {
		t.Fatal(err)
	}
	if !hasKind(e.repos.audit, domain.AuditPasskeyAdded, "Phone") || !hasKind(e.repos.audit, domain.AuditPasskeyRemoved, "Pixel") ||
		!hasKind(e.repos.audit, domain.AuditPasskeyRenamed, "Pixel") {
		t.Errorf("audit = %+v", e.repos.audit)
	}
}

func hasKind(evs []domain.AuditEvent, kind domain.AuditKind, detail string) bool {
	return slices.ContainsFunc(evs, func(e domain.AuditEvent) bool { return e.Kind == kind && e.Detail == detail })
}

// A passkey signs in alone, without the email; as a second factor, it finishes a password sign-in.
func TestPasskeySignIn(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	e.addPasskey(t, token, "k1", "Phone")

	c, err := e.svc.SignInOptions()
	if err != nil {
		t.Fatal(err)
	}
	u, session, err := e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "k1", ana.ID))
	if err != nil || u.ID != ana.ID {
		t.Fatalf("sign-in: %+v, %v", u, err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, session); !slices.Equal(sess.AMR, []string{"hwk", "mfa"}) || sess.MFAAt == nil {
		t.Errorf("session = %+v", sess)
	}
	if !hasKind(e.repos.audit, domain.AuditSignIn, "hwk mfa") {
		t.Errorf("audit = %+v", e.repos.audit)
	}
	if p, _ := e.repos.GetPasskeyByCredentialID(ctx, "k1"); string(p.Credential) != "0+" || p.LastUsedAt == nil {
		t.Errorf("record not updated: %+v", p)
	}
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "k1", ana.ID))
	is(t, "the same ceremony twice", err, ErrPasskeyRefused)
	c, _ = e.svc.SignInOptions()
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "unknown", ana.ID))
	is(t, "an unknown passkey", err, ErrPasskeyRefused)
	c, _ = e.svc.SignInOptions()
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "k1", admin.ID))
	is(t, "someone else's account", err, ErrPasskeyRefused)
	c, _ = e.svc.SignInOptions()
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, []byte(`{"id":"k1","user":"`+ana.ID+`","challenge":"forged"}`))
	is(t, "a forged answer", err, ErrPasskeyRefused)
	if !hasKind(e.repos.audit, domain.AuditSignInFailed, "passkey") {
		t.Errorf("the failure isn't logged: %+v", e.repos.audit)
	}

	// As the second factor of a password sign-in.
	step := e.secondStep(t, "ana@b.c")
	if !slices.Equal(step.Methods, []string{"recovery", "passkey"}) {
		t.Errorf("methods = %v", step.Methods)
	}
	_, err = e.svc.SecondStepOptions(ctx, "forged")
	is(t, "options for no sign-in", err, ErrSignInExpired)
	c, err = e.svc.SecondStepOptions(ctx, step.Token)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Ceremony: c.ID, Credential: answer(c.Options, "k1", admin.ID)})
	is(t, "another account's key", err, ErrPasskeyRefused)
	c, _ = e.svc.SecondStepOptions(ctx, step.Token)
	_, session, err = e.svc.FinishSignIn(ctx, step.Token, Proof{Ceremony: c.ID, Credential: answer(c.Options, "k1", ana.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, session); !slices.Equal(sess.AMR, []string{"pwd", "hwk", "mfa"}) {
		t.Errorf("session = %+v", sess)
	}

	ana, _ = e.repos.GetUserByEmail(ctx, "ana@b.c")
	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	c, _ = e.svc.SignInOptions()
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, answer(c.Options, "k1", ana.ID))
	is(t, "banned", err, ErrBanned)
}

// A passkey whose signature counter went back is held by two devices: refused, and logged.
func TestClonedPasskey(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	e.addPasskey(t, token, "k1", "Phone")
	c, _ := e.svc.SignInOptions()
	var a fakeAnswer
	_ = json.Unmarshal(answer(c.Options, "k1", ana.ID), &a)
	a.Cloned = true
	cloned, _ := json.Marshal(a)
	_, _, err := e.svc.PasskeySignIn(ctx, c.ID, cloned)
	is(t, "cloned", err, ErrPasskeyRefused)
	if !hasKind(e.repos.audit, domain.AuditPasskeyCloned, "Phone") {
		t.Errorf("audit = %+v", e.repos.audit)
	}
	if p, _ := e.repos.GetPasskeyByCredentialID(ctx, "k1"); p.LastUsedAt != nil {
		t.Errorf("used: %+v", p)
	}
}

func TestPasskeysOff(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, err := e.svc.PasskeyOptions(ctx, admin, domain.Session{}, pw)
	is(t, "add", err, ErrPasskeysOff)
	_, err = e.svc.SignInOptions()
	is(t, "sign in", err, ErrPasskeysOff)
	if st, _ := e.svc.AuthState(ctx, ""); st.Passkeys {
		t.Error("passkeys on")
	}

	on := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin = on.admin(t)
	_, err = on.svc.StepUpOptions(ctx, admin)
	is(t, "no passkey yet", err, ErrNoPasskey)
	on.svc.opts.Passkeys.(*fakeWebAuthn).fail = true
	if _, err := on.svc.SignInOptions(); err == nil || errors.Is(err, ErrPasskeysOff) {
		t.Errorf("library down: %v", err)
	}
	on.repos.fail["ListPasskeys"] = true
	_, err = on.svc.StepUpOptions(ctx, admin)
	is(t, "storage down", err, errStorage)
}

// Once the account has a second factor, changing its factors takes one passed within AdminMFAWindow: a stolen session
// and password alone can't swap one in. The first factor signs out the other sessions, as a new password does.
func TestFactorChangesNeedStepUp(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	_, other, err := e.svc.Login(ctx, "ana@b.c", pw, "")
	if err != nil {
		t.Fatal(err)
	}
	p := e.addPasskey(t, token, "k1", "Phone")
	if _, _, err := e.svc.Authenticate(ctx, other); err == nil {
		t.Error("the first factor left the other sessions signed in")
	}
	_, sess, _ := e.svc.Authenticate(ctx, token)
	at := *sess.MFAAt
	e.clock.advance(time.Minute)
	e.addPasskey(t, token, "k2", "Laptop")
	if _, sess, _ := e.svc.Authenticate(ctx, token); !sess.MFAAt.Equal(at) {
		t.Errorf("a second passkey passed the second factor: %v", sess.MFAAt)
	}

	e.clock.advance(AdminMFAWindow)
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	_, err = e.svc.BeginTOTP(ctx, ana, sess, pw)
	is(t, "add an app", err, ErrStepUpRequired)
	_, err = e.svc.PasskeyOptions(ctx, ana, sess, pw)
	is(t, "add a passkey", err, ErrStepUpRequired)
	is(t, "rename", e.svc.RenamePasskey(ctx, ana, sess, p.ID, "Mine"), ErrStepUpRequired)
	is(t, "delete", e.svc.DeletePasskey(ctx, ana, sess, p.ID, pw), ErrStepUpRequired)

	c, _ := e.svc.StepUpOptions(ctx, ana)
	if err := e.svc.StepUp(ctx, ana, sess, Proof{Ceremony: c.ID, Credential: answer(c.Options, "k1", ana.ID)}); err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	if err := e.svc.RenamePasskey(ctx, ana, sess, p.ID, "Pixel"); err != nil {
		t.Error(err)
	}
	is(t, "delete, wrong password", e.svc.DeletePasskey(ctx, ana, sess, p.ID, "nope"), ErrWrongPassword)
	if err := e.svc.DeletePasskey(ctx, ana, sess, p.ID, pw); err != nil {
		t.Error(err)
	}
}

// The first passkey comes with recovery codes, shown once: they pass the second step as the authenticator app's do.
func TestPasskeyRecoveryCodes(t *testing.T) {
	e := newEnv(t, false, Options{Passkeys: &fakeWebAuthn{}})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	first := e.addPasskey(t, token, "k1", "Phone")
	if len(first.RecoveryCodes) != recoveryCodeCount || first.Name != "Phone" {
		t.Fatalf("first passkey %+v", first)
	}
	if second := e.addPasskey(t, token, "k2", "Key"); second.RecoveryCodes != nil {
		t.Errorf("the second passkey's codes %v", second.RecoveryCodes)
	}
	step := e.secondStep(t, "ana@b.c")
	if !slices.Contains(step.Methods, "recovery") {
		t.Fatalf("methods %v", step.Methods)
	}
	if _, _, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: first.RecoveryCodes[0]}); err != nil {
		t.Fatalf("a recovery code: %v", err)
	}
	if st, _ := e.svc.MFAState(ctx, ana); st.RecoveryCodes != recoveryCodeCount-1 {
		t.Errorf("codes left %d", st.RecoveryCodes)
	}

	bo, boToken := e.member(t, admin, "bo@b.c", "Bo")
	_, sess, _ := e.svc.Authenticate(ctx, boToken)
	c, _ := e.svc.PasskeyOptions(ctx, bo, sess, pw)
	e.repos.fail["AddRecoveryCodes"] = true
	_, err := e.svc.AddPasskey(ctx, bo, sess, c.ID, "Phone", answer(c.Options, "k3", bo.ID))
	is(t, "storage", err, errStorage)
}
