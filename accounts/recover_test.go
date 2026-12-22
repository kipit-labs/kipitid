package accounts_test

import (
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// resetToken hands out a reset link to the account id, as an admin without email does, and returns its token.
func (e *env) resetToken(t *testing.T, admin user, id string) string {
	t.Helper()
	link, _, err := e.svc.PasswordLink(ctx, admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return tokenOf(t, link)
}

// recover adds passkey id to the account of the reset token, with code for its second factor.
func (e *env) recover(t *testing.T, token, code, id string) (user, string, accounts.NewPasskey, error) {
	t.Helper()
	st, err := e.svc.RecoverOptions(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	var userID string
	if r, err := e.repos.FindReset(ctx, accounts.HashToken(token)); err == nil {
		userID = r.UserID
	}
	return e.svc.RecoverWithPasskey(ctx, token, code, "", st.ID, "New phone", accountstest.Answer(st.Options, id, userID))
}

// An account without a second factor gets a passkey with the link alone, as it would a new password: every other
// session ends, and the passkey signs in.
func TestRecoverWithoutSecondFactor(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin := e.admin(t)
	ana, old := e.member(t, admin, "ana@b.c", "Ana")
	token := e.resetToken(t, admin, ana.ID)
	st, err := e.svc.RecoverOptions(ctx, token)
	if err != nil || st.Code || st.ID == "" {
		t.Fatalf("options %+v, %v", st, err)
	}
	for name, bad := range map[string]struct {
		token, ceremony, name string
		want                  error
	}{
		"no name":          {token, st.ID, " ", accounts.ErrPasskeyName},
		"an unknown link":  {"nope", st.ID, "Phone", accounts.ErrInvalidReset},
		"another ceremony": {token, "nope", "Phone", accounts.ErrPasskeyRefused},
	} {
		_, _, _, err := e.svc.RecoverWithPasskey(ctx, bad.token, "", "", bad.ceremony, bad.name, accountstest.Answer(st.Options, "k1", ana.ID))
		is(t, name, err, bad.want)
	}
	_, _, _, err = e.svc.RecoverWithPasskey(ctx, token, "", "", st.ID, "Phone", []byte(`{"challenge":"stolen"}`))
	is(t, "a wrong answer", err, accounts.ErrPasskeyRefused)

	u, session, added, err := e.recover(t, token, "", "k1")
	if err != nil || u.ID != ana.ID || added.Name != "New phone" || len(added.RecoveryCodes) != accounts.RecoveryCodeCount {
		t.Fatalf("recover = %+v %+v, %v", u, added, err)
	}
	if _, sess, err := e.svc.Authenticate(ctx, session); err != nil || !slices.Equal(sess.AMR, []string{"hwk", "mfa"}) || sess.MFAAt == nil {
		t.Errorf("new session %+v, %v", sess, err)
	}
	if _, _, err := e.svc.Authenticate(ctx, old); err == nil {
		t.Error("the old session is still signed in")
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != accounts.AuditPasskeyRecovered || ev.Email != "ana@b.c" || ev.Detail != "New phone" {
		t.Errorf("event %+v", ev)
	}
	_, err = e.svc.RecoverOptions(ctx, token)
	is(t, "the link is used", err, accounts.ErrInvalidReset)
}

// With a second factor, the link is the first step only: a code passes the second, and without one nothing is added.
func TestRecoverWithSecondFactor(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin := e.admin(t)
	ana, anaToken := e.member(t, admin, "ana@b.c", "Ana")
	codes := e.addPasskey(t, anaToken, "lost", "Phone").RecoveryCodes
	token := e.resetToken(t, admin, ana.ID)
	if st, err := e.svc.RecoverOptions(ctx, token); err != nil || !st.Code {
		t.Fatalf("options %+v, %v", st, err)
	}
	_, _, _, err := e.recover(t, token, "wrong", "k1")
	is(t, "a wrong code", err, accounts.ErrWrongCode)
	_, _, _, err = e.recover(t, token, codes[0], "lost")
	is(t, "the same passkey", err, accounts.ErrPasskeyExists)
	token = e.resetToken(t, admin, ana.ID)
	_, _, added, err := e.recover(t, token, codes[1], "k1")
	if err != nil || added.RecoveryCodes != nil {
		t.Fatalf("recover %+v, %v", added, err)
	}

	// No recovery code left, no authenticator app: only an admin can help.
	e.repos.UseUpRecoveryCodes(ana.ID)
	_, err = e.svc.RecoverOptions(ctx, e.resetToken(t, admin, ana.ID))
	is(t, "no code left", err, accounts.ErrRecoveryNeedsAdmin)
}

func TestRecoverRefused(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.RecoverOptions(ctx, e.resetToken(t, admin, ana.ID))
	is(t, "passkeys off", err, accounts.ErrPasskeysOff)

	e = newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin = e.admin(t)
	ana, _ = e.member(t, admin, "ana@b.c", "Ana")
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	anaLink, boLink := e.resetToken(t, admin, ana.ID), e.resetToken(t, admin, bo.ID)
	_ = e.svc.Ban(ctx, admin, ana.ID, "spam")
	_, err = e.svc.RecoverOptions(ctx, anaLink)
	is(t, "banned", err, accounts.ErrBanned)
	e.repos.Forget(bo.ID)
	_, err = e.svc.RecoverOptions(ctx, boLink)
	is(t, "deleted", err, accounts.ErrInvalidReset)
}

func TestRecoverStorage(t *testing.T) {
	for _, fail := range []string{"FindReset", "GetUser", "ListPasskeys", "ConsumeReset", "CreatePasskey", "AddRecoveryCodes",
		"DeleteUserSessions", "DeleteResets", "CreateSession"} {
		t.Run(fail, func(t *testing.T) {
			e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
			admin := e.admin(t)
			ana, _ := e.member(t, admin, "ana@b.c", "Ana")
			token := e.resetToken(t, admin, ana.ID)
			st, _ := e.svc.RecoverOptions(ctx, token)
			e.repos.Fail[fail] = true
			_, _, _, err := e.svc.RecoverWithPasskey(ctx, token, "", "", st.ID, "Phone", accountstest.Answer(st.Options, "k1", ana.ID))
			is(t, "recover", err, accountstest.ErrStorage)
			if fail == "FindReset" || fail == "GetUser" || fail == "ListPasskeys" {
				_, err = e.svc.RecoverOptions(ctx, token)
				is(t, "options", err, accountstest.ErrStorage)
			}
		})
	}
}
