package accounts_test

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

func TestUsernameRules(t *testing.T) {
	for _, c := range []struct {
		in, want string
		err      error
	}{
		{"ana", "ana", nil},
		{" Ana.B ", "ana.b", nil},
		{"a_b-c.9", "a_b-c.9", nil},
		{strings.Repeat("a", 32), strings.Repeat("a", 32), nil},
		{"ab", "", accounts.ErrInvalidUsername},
		{strings.Repeat("a", 33), "", accounts.ErrInvalidUsername},
		{".ana", "", accounts.ErrInvalidUsername},
		{"ana-", "", accounts.ErrInvalidUsername},
		{"an..a", "", accounts.ErrInvalidUsername},
		{"an-_a", "", accounts.ErrInvalidUsername},
		{"an a", "", accounts.ErrInvalidUsername},
		{"anaé", "", accounts.ErrInvalidUsername},
		{"ana@b.c", "", accounts.ErrInvalidUsername},
		{"Admin", "", accounts.ErrUsernameReserved},
		{"kipitid", "kipitid", nil}, // the app's own names are the app's to reserve
	} {
		got, err := accounts.Username(c.in)
		if got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
		is(t, c.in, err, c.err)
	}
}

// A username is the account's own pick, checked, audited with the old one; another account's, even a former one,
// is refused.
func TestSetUsername(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	ana.Username = "" // an account from before usernames
	me, err := e.svc.SetUsername(ctx, ana, " Ana ")
	if err != nil || me.Username != "ana" || e.get(t, ana.ID).Username != "ana" {
		t.Fatalf("set: %+v, %v", me, err)
	}
	lastEvent := func() accounts.AuditEvent { evs := e.repos.Events(); return evs[len(evs)-1] }
	last := lastEvent()
	if last.Kind != accounts.AuditUsernameChanged || last.Email != "ana@b.c" || last.Detail != "ana" {
		t.Errorf("audit %+v", last)
	}
	n := len(e.repos.Events())
	if _, err := e.svc.SetUsername(ctx, me, "ana"); err != nil {
		t.Errorf("the same again: %v", err)
	}
	if len(e.repos.Events()) != n {
		t.Error("an unchanged name audited")
	}
	me, err = e.svc.SetUsername(ctx, me, "anna")
	if err != nil || lastEvent().Detail != "ana → anna" {
		t.Errorf("renamed: %v, %+v", err, lastEvent())
	}
	_, err = e.svc.SetUsername(ctx, admin, "ana")
	is(t, "Ana's old name", err, accounts.ErrUsernameTaken)
	_, err = e.svc.SetUsername(ctx, admin, "a")
	is(t, "invalid", err, accounts.ErrInvalidUsername)
	e.repos.Fail["SetUsername"] = true
	_, err = e.svc.SetUsername(ctx, me, "anne")
	is(t, "storage", err, accountstest.ErrStorage)
}

// The app reserves its own names on top of the generic ones, for new accounts and renames alike.
func TestAppReservedUsernames(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{ReservedUsernames: []string{"kipitfit"}})
	admin := e.admin(t)
	_, err := e.svc.Username(" KipitFit ")
	is(t, "the app's", err, accounts.ErrUsernameReserved)
	_, err = e.svc.Username("root")
	is(t, "generic", err, accounts.ErrUsernameReserved)
	_, err = e.svc.SetUsername(ctx, admin, "kipitfit")
	is(t, "rename", err, accounts.ErrUsernameReserved)
	inv, _ := e.svc.CreateInvite(ctx, admin, "ana@b.c", false)
	_, _, err = e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", "kipitfit", pw)
	is(t, "new account", err, accounts.ErrUsernameReserved)
}

// Without usernames, no one picks one.
func TestUsernamesOff(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Usernames = false })
	_, err := e.svc.SetUsername(ctx, admin, "ana")
	is(t, "off", err, accounts.ErrUsernamesOff)
}
