package accounts_test

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

func TestChangePassword(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, other, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, token)
	is(t, "wrong current", e.svc.ChangePassword(ctx, admin, here, "nope", "new password!"), accounts.ErrWrongPassword)
	is(t, "short", e.svc.ChangePassword(ctx, admin, here, pw, "short"), accounts.ErrPasswordShort)
	if err := e.svc.ChangePassword(ctx, admin, here, pw, "new password!"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("this session signed out: %v", err)
	}
	_, _, err := e.svc.Authenticate(ctx, other)
	is(t, "other session", err, accounts.ErrSignedOut)
	_, _, err = e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "old password", err, accounts.ErrWrongCredentials)
	if _, _, err := e.svc.Login(ctx, "admin@example.com", "new password!", ""); err != nil {
		t.Fatal(err)
	}
}

func TestRequestPasswordReset(t *testing.T) {
	off := newEnv(t, false, accounts.Options[user]{})
	off.admin(t)
	is(t, "no mail server", off.svc.RequestPasswordReset(ctx, "admin@example.com"), accounts.ErrEmailDisabled)

	e := newEnv(t, true, accounts.Options[user]{})
	admin := e.admin(t)
	// request asks, then waits for the email sent in the background.
	request := func(email string) error {
		err := e.svc.RequestPasswordReset(ctx, email)
		e.svc.Wait()
		return err
	}
	is(t, "bad email", e.svc.RequestPasswordReset(ctx, "nope"), accounts.ErrInvalidEmail)
	if err := request("nobody@example.com"); err != nil || len(e.mailer.Sent) != 0 {
		t.Fatalf("unknown email: %v, sent %v", err, e.mailer.Sent)
	}
	_, other, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err := request("Admin@example.com"); err != nil || len(e.mailer.Sent) != 1 {
		t.Fatalf("reset: %v, sent %v", err, e.mailer.Sent)
	}
	m := e.mailer.Sent[0]
	if m.To != "admin@example.com" || m.Subject != "Reset your password" {
		t.Errorf("mail = %+v", m)
	}
	link := linkIn(m.Body)
	// Asked again within the cooldown: nothing more is sent, the first link still works.
	_ = e.svc.RequestPasswordReset(ctx, "admin@example.com")
	if e.svc.Wait(); len(e.mailer.Sent) != 1 {
		t.Errorf("sent again within the cooldown")
	}
	_, _, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "short", "")
	is(t, "short", err, accounts.ErrPasswordShort)
	u, token, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "new password!", "")
	if err != nil || u.ID != admin.ID || token == "" {
		t.Fatalf("reset = %+v, %v", u, err)
	}
	_, _, err = e.svc.Authenticate(ctx, other)
	is(t, "old sessions", err, accounts.ErrSignedOut)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password", "")
	is(t, "used twice", err, accounts.ErrInvalidReset)

	e.clock.Advance(time.Minute)
	_ = e.svc.RequestPasswordReset(ctx, "admin@example.com")
	if e.svc.Wait(); len(e.mailer.Sent) != 2 {
		t.Fatal("no email after the cooldown")
	}
	link = linkIn(e.mailer.Sent[1].Body)
	e.clock.Advance(accounts.ResetTTL)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password", "")
	is(t, "expired", err, accounts.ErrInvalidReset)

	// An undelivered email answers the same, and doesn't hold the cooldown.
	e.mailer.Failing = true
	if err := e.svc.RequestPasswordReset(ctx, "admin@example.com"); err != nil {
		t.Errorf("a failed send tells: %v", err)
	}
	e.svc.Wait()
	e.mailer.Failing = false
	if err := request("admin@example.com"); err != nil || len(e.mailer.Sent) != 3 {
		t.Errorf("retry after a failed send: %v, %d sent", err, len(e.mailer.Sent))
	}
}

// The form answers before anything is looked up or sent: how long it takes, or whether the mail server is up, tells
// nothing of who has an account.
func TestResetEmailInBackground(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{})
	e.admin(t)
	e.mailer.Block = make(chan struct{})
	if err := e.svc.RequestPasswordReset(ctx, "admin@example.com"); err != nil {
		t.Fatal(err)
	}
	close(e.mailer.Block) // returned while the mail server hung
	e.svc.Wait()
	if len(e.mailer.Sent) != 1 {
		t.Errorf("sent %v", e.mailer.Sent)
	}
}

// A reset unlocks a locked account: it proves the person holds the email or an admin's trust.
func TestResetUnlocks(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	for range accounts.MaxFailures {
		_, _, _ = e.svc.Login(ctx, "ana@b.c", "wrong password", "")
	}
	_, _, err := e.svc.Login(ctx, "ana@b.c", pw, "")
	is(t, "locked", err, accounts.ErrLocked)
	link, emailed, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil || emailed {
		t.Fatalf("link = %v, %v", emailed, err)
	}
	if _, _, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "new password!", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Login(ctx, "ana@b.c", "new password!", ""); err != nil {
		t.Errorf("still locked after a reset: %v", err)
	}
}

// With email on, the link goes to the person only: the admin never sees it, so they can't use it themselves.
func TestPasswordLink(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, _, err := e.svc.PasswordLink(ctx, ana, admin.ID)
	is(t, "member", err, accounts.ErrNotAdmin)
	_, _, err = e.svc.PasswordLink(ctx, admin, "nope")
	is(t, "unknown", err, accounts.ErrNotFound)
	link, emailed, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil || !emailed || link != "" || len(e.mailer.Sent) != 1 || e.mailer.Sent[0].Subject != "Choose a new password" {
		t.Fatalf("link = %q %v %v, sent %+v", link, emailed, err, e.mailer.Sent)
	}
	first := linkIn(e.mailer.Sent[0].Body)
	_, _, _ = e.svc.PasswordLink(ctx, admin, ana.ID)
	second := linkIn(e.mailer.Sent[1].Body)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, first), "new password!", "")
	is(t, "replaced link", err, accounts.ErrInvalidReset)
	e.clock.Advance(accounts.AdminResetTTL - time.Minute)
	if _, _, err := e.svc.ResetPassword(ctx, tokenOf(t, second), "new password!", ""); err != nil {
		t.Fatal(err)
	}
	evs := e.repos.Events()
	ev := evs[len(evs)-2]
	if ev.Kind != accounts.AuditPasswordLink || ev.Email != "ana@b.c" || ev.Actor != "admin@example.com" {
		t.Errorf("event = %+v", ev)
	}

	// Undelivered, it fails and leaves no link behind.
	e.mailer.Failing = true
	_, _, err = e.svc.PasswordLink(ctx, admin, ana.ID)
	if resets, _ := e.repos.Links(); err == nil || resets != 0 {
		t.Errorf("failed send: %v, %d links", err, resets)
	}
	e.mailer.Failing = false

	// Not for an admin: another admin would take their account.
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	_, _, err = e.svc.PasswordLink(ctx, admin, bo.ID)
	is(t, "an admin", err, accounts.ErrAdminUser)

	// A banned account gets no link, and one handed out before the ban stops working.
	_, _, _ = e.svc.PasswordLink(ctx, admin, ana.ID)
	link = linkIn(e.mailer.Sent[len(e.mailer.Sent)-1].Body)
	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.PasswordLink(ctx, admin, ana.ID)
	is(t, "banned", err, accounts.ErrBannedUser)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password", "")
	is(t, "banned reset", err, accounts.ErrBanned)
}

// Without email, the admin copies the link to the person; a deleted account's link stops working.
func TestPasswordLinkWithoutEmail(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	link, emailed, err := e.svc.PasswordLink(ctx, admin, bo.ID)
	if err != nil || emailed || link == "" {
		t.Fatalf("link = %q %v %v", link, emailed, err)
	}
	e.repos.Forget(bo.ID)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password", "")
	is(t, "deleted", err, accounts.ErrInvalidReset)
}

// Wrong current passwords lock the account's password checks: a stolen session can't guess its way to changing the
// password or deleting the account.
func TestCurrentPasswordLock(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, token)
	for i := range accounts.MaxFailures {
		if i%2 == 0 {
			is(t, "wrong", e.svc.ChangePassword(ctx, admin, here, "guess guess", "new password!"), accounts.ErrWrongPassword)
		} else {
			is(t, "wrong", e.svc.DeleteMe(ctx, admin, accounts.Session{}, "guess guess"), accounts.ErrWrongPassword)
		}
	}
	is(t, "change, locked", e.svc.ChangePassword(ctx, admin, here, pw, "new password!"), accounts.ErrLocked)
	is(t, "delete, locked", e.svc.DeleteMe(ctx, admin, accounts.Session{}, pw), accounts.ErrLocked)
	e.clock.Advance(accounts.LockWindow)
	if err := e.svc.ChangePassword(ctx, admin, here, pw, "new password!"); err != nil {
		t.Errorf("after the window: %v", err)
	}
}
