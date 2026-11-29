package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func TestChangePassword(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, other, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, token)
	is(t, "wrong current", e.svc.ChangePassword(ctx, admin, here, "nope", "new password!"), ErrWrongPassword)
	is(t, "short", e.svc.ChangePassword(ctx, admin, here, pw, "short"), errPasswordShort)
	if err := e.svc.ChangePassword(ctx, admin, here, pw, "new password!"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("this session signed out: %v", err)
	}
	_, _, err := e.svc.Authenticate(ctx, other)
	is(t, "other session", err, ErrSignedOut)
	_, _, err = e.svc.Login(ctx, "admin@example.com", pw, "")
	is(t, "old password", err, ErrWrongCredentials)
	if _, _, err := e.svc.Login(ctx, "admin@example.com", "new password!", ""); err != nil {
		t.Fatal(err)
	}
}

func TestRequestPasswordReset(t *testing.T) {
	off := newEnv(t, false, Options{})
	off.admin(t)
	is(t, "no mail server", off.svc.RequestPasswordReset(ctx, "admin@example.com"), ErrEmailDisabled)

	e := newEnv(t, true, Options{})
	admin := e.admin(t)
	// request asks, then waits for the email sent in the background.
	request := func(email string) error {
		err := e.svc.RequestPasswordReset(ctx, email)
		e.svc.Wait()
		return err
	}
	is(t, "bad email", e.svc.RequestPasswordReset(ctx, "nope"), ErrInvalidEmail)
	if err := request("nobody@example.com"); err != nil || len(e.mailer.sent) != 0 {
		t.Fatalf("unknown email: %v, sent %v", err, e.mailer.sent)
	}
	_, other, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	if err := request("Admin@example.com"); err != nil || len(e.mailer.sent) != 1 {
		t.Fatalf("reset: %v, sent %v", err, e.mailer.sent)
	}
	m := e.mailer.sent[0]
	if m.to != "admin@example.com" || m.subject != "Reset your password" {
		t.Errorf("mail = %+v", m)
	}
	link := linkIn(m.body)
	// Asked again within the cooldown: nothing more is sent, the first link still works.
	_ = e.svc.RequestPasswordReset(ctx, "admin@example.com")
	if e.svc.Wait(); len(e.mailer.sent) != 1 {
		t.Errorf("sent again within the cooldown")
	}
	_, _, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "short")
	is(t, "short", err, errPasswordShort)
	u, token, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "new password!")
	if err != nil || u.ID != admin.ID || token == "" {
		t.Fatalf("reset = %+v, %v", u, err)
	}
	_, _, err = e.svc.Authenticate(ctx, other)
	is(t, "old sessions", err, ErrSignedOut)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password")
	is(t, "used twice", err, ErrInvalidReset)

	e.clock.advance(resetCooldown)
	_ = e.svc.RequestPasswordReset(ctx, "admin@example.com")
	if e.svc.Wait(); len(e.mailer.sent) != 2 {
		t.Fatal("no email after the cooldown")
	}
	link = linkIn(e.mailer.sent[1].body)
	e.clock.advance(ResetTTL)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password")
	is(t, "expired", err, ErrInvalidReset)

	// An undelivered email answers the same, and doesn't hold the cooldown.
	e.mailer.failing = true
	if err := e.svc.RequestPasswordReset(ctx, "admin@example.com"); err != nil {
		t.Errorf("a failed send tells: %v", err)
	}
	e.svc.Wait()
	e.mailer.failing = false
	if err := request("admin@example.com"); err != nil || len(e.mailer.sent) != 3 {
		t.Errorf("retry after a failed send: %v, %d sent", err, len(e.mailer.sent))
	}
}

// The form answers before anything is looked up or sent: how long it takes, or whether the mail server is up, tells
// nothing of who has an account.
func TestResetEmailInBackground(t *testing.T) {
	e := newEnv(t, true, Options{})
	e.admin(t)
	e.mailer.block = make(chan struct{})
	if err := e.svc.RequestPasswordReset(ctx, "admin@example.com"); err != nil {
		t.Fatal(err)
	}
	close(e.mailer.block) // returned while the mail server hung
	e.svc.Wait()
	if len(e.mailer.sent) != 1 {
		t.Errorf("sent %v", e.mailer.sent)
	}
}

// A reset unlocks a locked account: it proves the person holds the email or an admin's trust.
func TestResetUnlocks(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	for range maxFailures {
		_, _, _ = e.svc.Login(ctx, "ana@b.c", "wrong password", "")
	}
	_, _, err := e.svc.Login(ctx, "ana@b.c", pw, "")
	is(t, "locked", err, ErrLocked)
	link, emailed, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil || emailed {
		t.Fatalf("link = %v, %v", emailed, err)
	}
	if _, _, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "new password!"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Login(ctx, "ana@b.c", "new password!", ""); err != nil {
		t.Errorf("still locked after a reset: %v", err)
	}
}

// With email on, the link goes to the person only: the admin never sees it, so they can't use it themselves.
func TestPasswordLink(t *testing.T) {
	e := newEnv(t, true, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, _, err := e.svc.PasswordLink(ctx, ana, admin.ID)
	is(t, "member", err, ErrNotAdmin)
	_, _, err = e.svc.PasswordLink(ctx, admin, "nope")
	is(t, "unknown", err, domain.ErrNotFound)
	link, emailed, err := e.svc.PasswordLink(ctx, admin, ana.ID)
	if err != nil || !emailed || link != "" || len(e.mailer.sent) != 1 || e.mailer.sent[0].subject != "Choose a new password" {
		t.Fatalf("link = %q %v %v, sent %+v", link, emailed, err, e.mailer.sent)
	}
	first := linkIn(e.mailer.sent[0].body)
	_, _, _ = e.svc.PasswordLink(ctx, admin, ana.ID)
	second := linkIn(e.mailer.sent[1].body)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, first), "new password!")
	is(t, "replaced link", err, ErrInvalidReset)
	e.clock.advance(AdminResetTTL - time.Minute)
	if _, _, err := e.svc.ResetPassword(ctx, tokenOf(t, second), "new password!"); err != nil {
		t.Fatal(err)
	}
	ev := e.repos.audit[len(e.repos.audit)-2]
	if ev.Kind != domain.AuditPasswordLink || ev.Email != "ana@b.c" || ev.Actor != "admin@example.com" {
		t.Errorf("event = %+v", ev)
	}

	// Undelivered, it fails and leaves no link behind.
	e.mailer.failing = true
	_, _, err = e.svc.PasswordLink(ctx, admin, ana.ID)
	if err == nil || len(e.repos.resets) != 0 {
		t.Errorf("failed send: %v, %d links", err, len(e.repos.resets))
	}
	e.mailer.failing = false

	// Not for an admin: another admin would take their account.
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true)
	_, _, err = e.svc.PasswordLink(ctx, admin, bo.ID)
	is(t, "an admin", err, ErrAdminUser)

	// A banned account gets no link, and one handed out before the ban stops working.
	_, _, _ = e.svc.PasswordLink(ctx, admin, ana.ID)
	link = linkIn(e.mailer.sent[len(e.mailer.sent)-1].body)
	if err := e.svc.Ban(ctx, admin, ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.PasswordLink(ctx, admin, ana.ID)
	is(t, "banned", err, ErrBannedUser)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password")
	is(t, "banned reset", err, ErrBanned)
}

// Without email, the admin copies the link to the person; a deleted account's link stops working.
func TestPasswordLinkWithoutEmail(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	link, emailed, err := e.svc.PasswordLink(ctx, admin, bo.ID)
	if err != nil || emailed || link == "" {
		t.Fatalf("link = %q %v %v", link, emailed, err)
	}
	delete(e.repos.users, bo.ID)
	_, _, err = e.svc.ResetPassword(ctx, tokenOf(t, link), "another password")
	is(t, "deleted", err, ErrInvalidReset)
}

// linkIn is the link in an email body.
func linkIn(body string) string {
	for _, f := range strings.Fields(body) {
		if strings.HasPrefix(f, "https://") {
			return f
		}
	}
	return ""
}

// Wrong current passwords lock the account's password checks: a stolen session can't guess its way to changing the
// password or deleting the account.
func TestCurrentPasswordLock(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	_, token, _ := e.svc.Login(ctx, "admin@example.com", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, token)
	for i := range maxFailures {
		if i%2 == 0 {
			is(t, "wrong", e.svc.ChangePassword(ctx, admin, here, "guess guess", "new password!"), ErrWrongPassword)
		} else {
			is(t, "wrong", e.svc.DeleteMe(ctx, admin, domain.Session{}, "guess guess"), ErrWrongPassword)
		}
	}
	is(t, "change, locked", e.svc.ChangePassword(ctx, admin, here, pw, "new password!"), ErrLocked)
	is(t, "delete, locked", e.svc.DeleteMe(ctx, admin, domain.Session{}, pw), ErrLocked)
	e.clock.advance(lockWindow)
	if err := e.svc.ChangePassword(ctx, admin, here, pw, "new password!"); err != nil {
		t.Errorf("after the window: %v", err)
	}
}
