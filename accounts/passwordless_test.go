package accounts_test

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// On a passkey-only instance, every account is made with a passkey (which brings recovery codes and signs in), and no
// password is asked for, set or checked.
func TestPasswordsOff(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{PasswordsOff: true, Passkeys: &accountstest.WebAuthn{}, Registration: true})
	if st, _ := e.svc.State(ctx, ""); !st.PasswordsOff {
		t.Errorf("state %+v", st)
	}
	_, _, err := e.svc.Setup(ctx, "setup", "admin@b.c", "Admin", "boss", pw)
	is(t, "setup with a password", err, accounts.ErrPasswordsOff)
	admin, token, codes, err := e.svc.SetupWithPasskey(ctx, "setup", "admin@b.c", "Admin", "boss", e.newPasskey(t, "k-admin"))
	if err != nil || len(codes) != accounts.RecoveryCodeCount || !admin.MFA {
		t.Fatalf("setup: %+v %v, %v", admin, codes, err)
	}
	admin = e.signsIn(t, "setup", token)
	if st, _ := e.svc.MFAState(ctx, admin); len(st.Passkeys) != 1 || st.Passkeys[0].Name != "Phone" || st.RecoveryCodes != accounts.RecoveryCodeCount {
		t.Errorf("admin's factors %+v", st)
	}
	_, sess, _ := e.svc.Authenticate(ctx, token)
	if err := e.svc.AdminAccess(admin, sess); err != nil {
		t.Errorf("the first admin: %v", err)
	}

	inv, _ := e.svc.CreateInvite(ctx, admin, "ana@b.c", false)
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", "ana", pw)
	is(t, "an invite with a password", err, accounts.ErrPasswordsOff)
	ana, anaToken, codes, err := e.svc.AcceptInviteWithPasskey(ctx, tokenOf(t, inv.Link), "Ana", "ana", e.newPasskey(t, "k-ana"))
	if err != nil || ana.Email != "ana@b.c" || len(codes) != accounts.RecoveryCodeCount || !ana.MFA {
		t.Fatalf("invite: %+v, %v", ana, err)
	}
	e.signsIn(t, "invite", anaToken)

	_, _, err = e.svc.Register(ctx, "bo@b.c", "Bo", "bob", pw)
	is(t, "a sign-up with a password", err, accounts.ErrPasswordsOff)
	if bo, token, _, err := e.svc.RegisterWithPasskey(ctx, "bo@b.c", "Bo", "bob", e.newPasskey(t, "k-bo")); err != nil || !bo.MFA {
		t.Fatal(bo, err)
	} else {
		e.signsIn(t, "sign-up", token)
	}

	_, _, err = e.svc.Login(ctx, "ana@b.c", pw, "")
	is(t, "password sign-in", err, accounts.ErrPasswordsOff)
	_, _, err = e.svc.ResetPassword(ctx, "token", pw, "")
	is(t, "password reset", err, accounts.ErrPasswordsOff)
	is(t, "password change", e.svc.ChangePassword(ctx, ana, accounts.Session{}, pw, "a new password"), accounts.ErrPasswordsOff)
	c, _ := e.svc.SignInOptions()
	if _, _, err := e.svc.PasskeySignIn(ctx, c.ID, accountstest.Answer(c.Options, "k-ana", ana.ID)); err != nil {
		t.Errorf("the passkey signs in: %v", err)
	}
}

func TestNewAccountPasskeyRefused(t *testing.T) {
	_, err := newEnv(t, false, accounts.Options[user]{PasswordsOff: true}).svc.NewAccountOptions("a@b.c", "A")
	is(t, "passkeys off", err, accounts.ErrPasskeysOff)
	e := newEnv(t, false, accounts.Options[user]{PasswordsOff: true, Passkeys: &accountstest.WebAuthn{}})
	_, err = e.svc.NewAccountOptions("a@b.c", strings.Repeat("a", accounts.MaxName+1))
	is(t, "a long name", err, accounts.ErrNameTooLong)
	signIn, _ := e.svc.SignInOptions()
	for name, bad := range map[string]struct {
		p    func() accounts.PasskeyAnswer
		want error
	}{
		"no passkey name":  {func() accounts.PasskeyAnswer { p := e.newPasskey(t, "k1"); p.Name = " "; return p }, accounts.ErrPasskeyName},
		"unknown ceremony": {func() accounts.PasskeyAnswer { p := e.newPasskey(t, "k1"); p.Ceremony = "nope"; return p }, accounts.ErrPasskeyRefused},
		"a sign-in's": {func() accounts.PasskeyAnswer {
			return accounts.PasskeyAnswer{Ceremony: signIn.ID, Name: "Phone", Credential: accountstest.Answer(signIn.Options, "k1", "")}
		}, accounts.ErrPasskeyRefused},
		"a wrong answer": {func() accounts.PasskeyAnswer {
			p := e.newPasskey(t, "k1")
			p.Credential = []byte(`{"challenge":"stolen"}`)
			return p
		}, accounts.ErrPasskeyRefused},
		"a bad username": {func() accounts.PasskeyAnswer { return e.newPasskey(t, "k1") }, accounts.ErrInvalidUsername},
	} {
		username := "boss"
		if name == "a bad username" {
			username = "-"
		}
		_, _, _, err := e.svc.SetupWithPasskey(ctx, "setup", "admin@b.c", "Admin", username, bad.p())
		is(t, name, err, bad.want)
	}
	for _, fail := range []string{"CreatePasskey", "AddRecoveryCodes", "CreateSession"} {
		t.Run(fail, func(t *testing.T) {
			e := newEnv(t, false, accounts.Options[user]{PasswordsOff: true, Passkeys: &accountstest.WebAuthn{}})
			e.repos.Fail[fail] = true
			_, _, _, err := e.svc.SetupWithPasskey(ctx, "setup", "admin@b.c", "Admin", "boss", e.newPasskey(t, "k1"))
			is(t, fail, err, accountstest.ErrStorage)
		})
	}
	// Two accounts can't hold one passkey.
	e = newEnv(t, false, accounts.Options[user]{PasswordsOff: true, Passkeys: &accountstest.WebAuthn{}, Registration: true})
	_, _, _, _ = e.svc.SetupWithPasskey(ctx, "setup", "admin@b.c", "Admin", "boss", e.newPasskey(t, "k1"))
	_, _, _, err = e.svc.RegisterWithPasskey(ctx, "bo@b.c", "Bo", "bob", e.newPasskey(t, "k1"))
	is(t, "a passkey taken", err, accounts.ErrPasskeyExists)
}

// With email, a sign-up asks no password: its link makes the passkey, and the account. A refused passkey leaves the
// link working.
func TestPasswordsOffSignUp(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{PasswordsOff: true, Passkeys: &accountstest.WebAuthn{}, Registration: true})
	_, _, _, _ = e.svc.SetupWithPasskey(ctx, "setup", "admin@b.c", "Admin", "boss", e.newPasskey(t, "k-admin"))
	is(t, "with a password", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", "zoe", pw, ""), accounts.ErrPasswordsOff)
	if err := e.svc.SignUp(ctx, "zoe@b.c", "Zoé", "zoe", "", ""); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	token := tokenOf(t, linkIn(e.mailer.Sent[len(e.mailer.Sent)-1].Body))
	_, _, err := e.svc.VerifySignUp(ctx, token)
	is(t, "without a passkey", err, accounts.ErrPasswordsOff)
	bad := e.newPasskey(t, "k-zoe")
	bad.Credential = []byte(`{}`)
	_, _, _, err = e.svc.VerifySignUpWithPasskey(ctx, token, bad)
	is(t, "a refused passkey", err, accounts.ErrPasskeyRefused)
	zoe, session, codes, err := e.svc.VerifySignUpWithPasskey(ctx, token, e.newPasskey(t, "k-zoe"))
	if err != nil || zoe.Username != "zoe" || zoe.EmailVerifiedAt == nil || len(codes) != accounts.RecoveryCodeCount || !zoe.MFA {
		t.Fatalf("verify: %+v, %v", zoe, err)
	}
	e.signsIn(t, "sign-up", session)

	// The reset emails add a passkey.
	if err := e.svc.RequestPasswordReset(ctx, "zoe@b.c"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := e.mailer.Sent[len(e.mailer.Sent)-1]; m.Subject != "Add a passkey to your kipitid account" || strings.Contains(m.Body, "new password") {
		t.Errorf("reset email %+v", m)
	}
	admin, _ := e.repos.GetUserByEmail(ctx, "admin@b.c")
	if _, _, err := e.svc.PasswordLink(ctx, admin, zoe.ID); err != nil || e.mailer.Sent[len(e.mailer.Sent)-1].Subject != "Add a passkey to your kipitid account" {
		t.Errorf("admin's link: %v %+v", err, e.mailer.Sent[len(e.mailer.Sent)-1])
	}
}

// Turned off on an instance with passwords, they stop working but are kept; what took one takes a second factor
// passed lately, or a provider's confirmation.
func TestPasswordsTurnedOff(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	e.addPasskey(t, token, "k1", "Phone")
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.PasswordsOff = true })
	ana, sess, _ := e.svc.Authenticate(ctx, token)
	if _, err := e.svc.PasskeyOptions(ctx, ana, sess, ""); err != nil {
		t.Errorf("the passkey passed lately: %v", err)
	}
	e.clock.Advance(accounts.ConfirmWindow)
	_, err := e.svc.PasskeyOptions(ctx, ana, sess, pw)
	is(t, "later, even with the password", err, accounts.ErrStepUpRequired)
	is(t, "delete the account later", e.svc.DeleteMe(ctx, ana, sess, pw), accounts.ErrConfirmRequired)
	if u, _ := e.repos.GetUser(ctx, ana.ID); u.PasswordHash == "" {
		t.Error("the password hash is gone")
	}
}
