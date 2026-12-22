package accounts_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// leaving is a kipitid world the app leaves as a sign-in there goes on: once it was checked, before it writes.
type leaving struct {
	*accountstest.Kipitid[user]
	leave func()
}

func (l leaving) Synced(u user) (*time.Time, bool) {
	l.leave()
	return l.Kipitid.Synced(u)
}

// racing is an app the boss names themself admin of as it leaves kipitid, and what leaves it.
func racing(t *testing.T) (e *homeEnv, bossUser user, leave func()) {
	t.Helper()
	e = newHomeEnv(t, true, true)
	bossUser, _, _ = e.signIn(t, boss)
	return e, bossUser, func() {
		if err := e.k.Leave(ctx, homeIssuer, bossUser.ID); err != nil {
			t.Error(err)
		}
	}
}

// refusedAfterLeaving checks err refused a sign-in the app left kipitid during, and that id got nothing from it.
func (e *homeEnv) refusedAfterLeaving(t *testing.T, err error, id string) {
	t.Helper()
	is(t, "a sign-in the app left kipitid during", err, accounts.ErrProviderUnavailable)
	if n := e.sessionsOf(t, id); n != 0 {
		t.Errorf("%d sessions from kipitid after leaving it", n)
	}
	if u := e.get(t, id); u.IsAdmin() {
		t.Error("kipitid's admin is admin of an app that left it")
	}
}

func TestLeaveDuringSignIn(t *testing.T) {
	e, bossUser, leave := racing(t)
	anaUser, _, _ := e.signIn(t, ana)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Kipitid = leaving{e.k, leave} })
	id := ana
	id.Admin, id.MFA = true, true
	_, _, err := e.svc.SignInHome(ctx, id)
	e.refusedAfterLeaving(t, err, anaUser.ID)
	if !e.get(t, bossUser.ID).IsAdmin() {
		t.Error("the admin named lost it")
	}
}

// The second step may come minutes after the first.
func TestLeaveBeforeSecondStep(t *testing.T) {
	e, _, leave := racing(t)
	anaUser, _, _ := e.signIn(t, ana)
	secret := e.enrolledBefore(t, anaUser.ID)
	_, _, err := e.svc.SignInHome(ctx, ana)
	var step *accounts.SecondStep
	if !errors.As(err, &step) {
		t.Fatalf("no second step: %v", err)
	}
	leave()
	_, _, err = e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	e.refusedAfterLeaving(t, err, anaUser.ID)
}

// Someone new, whose account is made just after: no session, and pending as the others once kipitid is gone.
func TestLeaveDuringFirstSignIn(t *testing.T) {
	e, bossUser, leave := racing(t)
	e.repos.Racing(leave)
	_, _, err := e.svc.SignInHome(ctx, ana)
	e.repos.Racing(nil)
	made, gerr := e.repos.GetUserByEmail(ctx, "ana@example.com")
	if gerr != nil {
		t.Fatal(gerr)
	}
	e.refusedAfterLeaving(t, err, made.ID)
	e.start(t, false)
	us, err := e.svc.Users(ctx, e.get(t, bossUser.ID))
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range us {
		if !u.Pending {
			t.Errorf("%s has no way in and isn't pending", u.Name)
		}
	}
}

// Someone linking their account keeps their password: kipitid can't sign them in any more.
func TestLeaveDuringLink(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, true, false)
	bossUser, _, _ := e.signIn(t, boss)
	e.repos.Racing(func() {
		if err := e.k.Leave(ctx, homeIssuer, bossUser.ID); err != nil {
			t.Error(err)
		}
	})
	_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
	e.repos.Racing(nil)
	is(t, "a link the app left kipitid during", err, accounts.ErrProviderUnavailable)
	e.start(t, false)
	if u, _, err := e.svc.Login(ctx, "bo@example.com", pw, ""); err != nil || u.ID != me.ID {
		t.Errorf("bo's password: %+v, %v", u, err)
	}
}

// Whether the app left can't be read after the write: refused, with nothing kept.
func TestLeftUnknownDuringSignIn(t *testing.T) {
	e, _, _ := racing(t)
	anaUser, _, _ := e.signIn(t, ana)
	before := e.sessionsOf(t, anaUser.ID)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Kipitid = leaving{e.k, func() { e.repos.Fail["Left"] = true }} })
	id := ana
	id.Admin, id.MFA = true, true
	_, _, err := e.svc.SignInHome(ctx, id)
	is(t, "Left failing after the check", err, errStorage)
	if u := e.get(t, anaUser.ID); u.IsAdmin() || e.sessionsOf(t, anaUser.ID) != before {
		t.Errorf("kept: admin %v, %d sessions", u.IsAdmin(), e.sessionsOf(t, anaUser.ID))
	}
}
