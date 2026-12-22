package accounts_test

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// emailEnv has the admin and Ana's account, signed in, on a server sending email or not.
func emailEnv(t *testing.T, mail bool) (e *env, admin, ana user, token string) {
	t.Helper()
	e = newEnv(t, mail, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}})
	admin = e.admin(t)
	ana, token = e.member(t, admin, "ana@b.c", "Ana")
	return e, admin, ana, token
}

// askEmail asks to change the account of token to email, and returns the token mailed to it.
func (e *env) askEmail(t *testing.T, token, email string) string {
	t.Helper()
	me, sess := e.session(t, token)
	if _, verify, err := e.svc.ChangeEmail(ctx, me, sess, email, pw); err != nil || !verify {
		t.Fatalf("ask for %s: verify %v, %v", email, verify, err)
	}
	m := e.mailer.Sent[len(e.mailer.Sent)-1]
	if m.To != strings.ToLower(strings.TrimSpace(email)) || !strings.Contains(m.Body, "https://id.example/confirm-email#token=") {
		t.Fatalf("mail = %+v", m)
	}
	return tokenOf(t, linkIn(m.Body))
}

// Nothing changes until the link sent to the new address is opened; then the account has it, verified, the reset
// links sent to the old one are dead, and the old one is told.
func TestChangeEmail(t *testing.T) {
	e, _, ana, token := emailEnv(t, true)
	if err := e.svc.RequestPasswordReset(ctx, "ana@b.c"); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	reset := tokenOf(t, linkIn(e.mailer.Sent[len(e.mailer.Sent)-1].Body))
	link := e.askEmail(t, token, " New@b.c ")
	if got := e.get(t, ana.ID); got.Email != "ana@b.c" {
		t.Fatalf("changed before the link: %q", got.Email)
	}
	me, _ := e.session(t, token)
	u, err := e.svc.ConfirmEmail(ctx, me, link)
	if err != nil || u.Email != "new@b.c" || u.EmailVerifiedAt == nil {
		t.Fatalf("confirm = %+v, %v", u, err)
	}
	if got := e.get(t, ana.ID); got.Email != "new@b.c" || got.EmailVerifiedAt == nil {
		t.Errorf("stored %+v", got)
	}
	e.svc.Wait()
	if m := e.mailer.Sent[len(e.mailer.Sent)-1]; m.To != "ana@b.c" || m.Subject != "Your kipitid email was changed" || !strings.Contains(m.Body, "new@b.c") {
		t.Errorf("notice = %+v", m)
	}
	if !hasKind(e.repos.Events(), accounts.AuditEmailChanged, "ana@b.c → new@b.c") {
		t.Errorf("audit = %+v", e.repos.Events())
	}
	_, err = e.svc.ConfirmEmail(ctx, u, link)
	is(t, "the link twice", err, accounts.ErrInvalidEmailChange)
	_, _, err = e.svc.ResetPassword(ctx, reset, "a new password", "")
	is(t, "the old address's reset link", err, accounts.ErrInvalidReset)
	_, _, err = e.svc.Login(ctx, "ana@b.c", pw, "")
	is(t, "sign-in with the old one", err, accounts.ErrWrongCredentials)
	if _, _, err := e.svc.Login(ctx, "new@b.c", pw, ""); err != nil {
		t.Errorf("sign-in with the new one: %v", err)
	}
}

func TestChangeEmailRefusals(t *testing.T) {
	e, _, _, token := emailEnv(t, true)
	me, sess := e.session(t, token)
	sent := len(e.mailer.Sent)
	for _, c := range []struct {
		what, email, password string
		want                  error
	}{
		{"not an address", "nope", pw, accounts.ErrInvalidEmail},
		{"a wrong password", "new@b.c", "nope", accounts.ErrWrongPassword},
		{"a wrong password tells nothing of the address", "admin@example.com", "nope", accounts.ErrWrongPassword},
		{"another account's", "Admin@example.com", pw, accounts.ErrEmailTaken},
		{"its own", "ana@b.c", pw, accounts.ErrEmailTaken},
	} {
		_, _, err := e.svc.ChangeEmail(ctx, me, sess, c.email, c.password)
		is(t, c.what, err, c.want)
	}
	if len(e.mailer.Sent) != sent {
		t.Errorf("a refused change sent %+v", e.mailer.Sent[sent:])
	}
	// A second factor on the account must have passed recently too, as for any change to how it signs in.
	e.enroll(t, token)
	e.clock.Advance(accounts.AdminMFAWindow)
	me, sess = e.session(t, token)
	_, _, err := e.svc.ChangeEmail(ctx, me, sess, "new@b.c", pw)
	is(t, "a stale second factor", err, accounts.ErrStepUpRequired)
}

// The link does nothing for another account, once replaced or expired, or once the account's sessions were ended:
// whoever asked may be whom that puts out.
func TestConfirmEmailRefusals(t *testing.T) {
	e, admin, ana, token := emailEnv(t, true)
	me, sess := e.session(t, token)
	confirm := func(what, link string) {
		t.Helper()
		_, err := e.svc.ConfirmEmail(ctx, me, link)
		is(t, what, err, accounts.ErrInvalidEmailChange)
	}
	confirm("no token", "")
	first := e.askEmail(t, token, "one@b.c")
	_, err := e.svc.ConfirmEmail(ctx, admin, first)
	is(t, "another account", err, accounts.ErrInvalidEmailChange)
	second := e.askEmail(t, token, "two@b.c")
	confirm("replaced", first)
	e.clock.Advance(accounts.ResetTTL)
	confirm("expired", second)

	for what, end := range map[string]func() error{
		"signed out elsewhere": func() error { return e.svc.RevokeOtherSessions(ctx, me, sess) },
		"a new password":       func() error { return e.svc.ChangePassword(ctx, me, sess, pw, pw) },
		"signed out by an admin": func() error {
			err := e.svc.RevokeUserSessions(ctx, admin, ana.ID)
			_, token, _ = e.svc.Login(ctx, "ana@b.c", pw, "")
			return err
		},
	} {
		link := e.askEmail(t, token, "new@b.c")
		if err := end(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		confirm(what, link)
		me, sess = e.session(t, token)
	}

	// The address got an account while the link waited.
	link := e.askEmail(t, token, "zoe@b.c")
	e.member(t, admin, "zoe@b.c", "Zoé")
	_, err = e.svc.ConfirmEmail(ctx, me, link)
	is(t, "taken meanwhile", err, accounts.ErrEmailTaken)
	if got := e.get(t, ana.ID); got.Email != "ana@b.c" {
		t.Errorf("email %q", got.Email)
	}
}

// A server sending no email changes the address at once, unverified.
func TestChangeEmailWithoutMail(t *testing.T) {
	e, _, ana, token := emailEnv(t, false)
	me, sess := e.session(t, token)
	u, verify, err := e.svc.ChangeEmail(ctx, me, sess, "new@b.c", pw)
	if err != nil || verify || u.Email != "new@b.c" || u.EmailVerifiedAt != nil {
		t.Fatalf("change = %+v, %v, %v", u, verify, err)
	}
	if got := e.get(t, ana.ID); got.Email != "new@b.c" || got.EmailVerifiedAt != nil {
		t.Errorf("stored %+v", got)
	}
}

func TestChangeEmailFailures(t *testing.T) {
	e, _, ana, token := emailEnv(t, true)
	me, sess := e.session(t, token)
	link := e.askEmail(t, token, "new@b.c")
	e.repos.Fail = map[string]bool{"SetEmail": true}
	_, err := e.svc.ConfirmEmail(ctx, me, link)
	is(t, "the store down", err, accountstest.ErrStorage)
	e.repos.Fail = map[string]bool{"GetUserByEmail": true}
	_, _, err = e.svc.ChangeEmail(ctx, me, sess, "new@b.c", pw)
	is(t, "the store down, asking", err, accountstest.ErrStorage)
	e.repos.Fail = nil
	e.mailer.Failing = true
	_, _, err = e.svc.ChangeEmail(ctx, me, sess, "new@b.c", pw)
	if err == nil {
		t.Error("a link that didn't go out isn't said")
	}
	if got := e.get(t, ana.ID); got.Email != "ana@b.c" {
		t.Errorf("email %q", got.Email)
	}
}

// The home provider's accounts change their email there: nothing changes it here but their next sign-in.
func TestHomeEmailFollows(t *testing.T) {
	e, _, _ := newLinkEnv(t, false, true, false)
	u, sess, token := e.signIn(t, ana)
	_, _, err := e.svc.ChangeEmail(ctx, u, sess, "new@b.c", "")
	is(t, "asking here", err, accounts.ErrAtProvider)
	_, err = e.svc.ConfirmEmail(ctx, u, "x")
	is(t, "a link here", err, accounts.ErrInvalidEmailChange)

	moved := ana
	moved.Email = "Ana@New.example"
	if got, _, _ := e.signIn(t, moved); got.ID != u.ID || got.Email != "ana@new.example" || e.get(t, u.ID).Email != "ana@new.example" {
		t.Errorf("after the change there: %+v", got)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("the earlier session: %v", err)
	}
	for what, email := range map[string]string{"another account's": "bo@example.com", "none": ""} {
		moved.Email = email
		if got, _, _ := e.signIn(t, moved); got.ID != u.ID || got.Email != "ana@new.example" {
			t.Errorf("%s: %+v", what, got)
		}
	}
	e.repos.Fail = map[string]bool{"SetEmail": true}
	moved.Email = "third@new.example"
	_, _, err = e.svc.SignInHome(ctx, moved)
	is(t, "the store down", err, accountstest.ErrStorage)
}

func TestChangeEmailLocalOff(t *testing.T) {
	e, me, token := newLinkEnv(t, true, true, false)
	_, sess, _ := e.svc.Authenticate(ctx, token)
	_, _, err := e.svc.ChangeEmail(ctx, me, sess, "new@b.c", pw)
	is(t, "ask", err, accounts.ErrLocalLoginOff)
	_, err = e.svc.ConfirmEmail(ctx, me, "x")
	is(t, "confirm", err, accounts.ErrLocalLoginOff)
}
