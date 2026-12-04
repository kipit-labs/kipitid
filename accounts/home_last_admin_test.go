package accounts_test

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// Local login on, the home provider's admins don't keep the last admin: it can take their group away at any sign-in.
// So the last admin of the app's own stays, whatever the provider's admins do; the provider's go as any admin does.
func TestLastLocalAdmin(t *testing.T) {
	e := newHomeEnv(t, false, false)
	local := e.admin(t)
	k, _, _ := e.signIn(t, boss)
	is(t, "the provider's admin demotes the last local one", e.svc.SetGroup(ctx, k, local.ID, accounts.GroupAdmin, false), accounts.ErrLastAdmin)
	is(t, "the last local admin leaves", e.svc.DeleteMe(ctx, local, accounts.Session{}, pw), accounts.ErrLastAdmin)
	is(t, "the provider's admin deletes the last local one", e.svc.DeleteUser(ctx, k, local.ID), accounts.ErrLastAdmin)
	if !e.get(t, local.ID).IsAdmin() {
		t.Fatal("no local admin left")
	}

	// Another local admin: either may go.
	bo, _ := e.member(t, local, "bo@b.c", "Bo")
	if err := e.svc.SetGroup(ctx, local, bo.ID, accounts.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetGroup(ctx, k, local.ID, accounts.GroupAdmin, false); err != nil {
		t.Errorf("a local admin with another: %v", err)
	}
	// The provider takes its admin's group away: the app keeps Bo.
	notAdmin := boss
	notAdmin.Admin = false
	e.signIn(t, notAdmin)
	if !e.get(t, bo.ID).IsAdmin() || e.get(t, k.ID).IsAdmin() {
		t.Errorf("after the provider's word: Bo %v, K %v", e.get(t, bo.ID).Groups, e.get(t, k.ID).Groups)
	}
}

// The provider manages only the admins it made: the last local admin, linked where they aren't admin, stays admin, in
// the session the link starts too, and still the last one with the provider's admins about.
func TestLinkKeepsTheLastLocalAdmin(t *testing.T) {
	e, bo, _ := newLinkEnv(t, false, false, false)
	admin, err := e.repos.GetUserByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetGroup(ctx, e.get(t, bo.ID), admin.ID, accounts.GroupAdmin, false); err != nil {
		t.Fatal(err)
	}
	_, token, err := e.svc.LinkHome(ctx, accounts.Identity{Subject: "sub-bo", Email: bo.Email}, pw, "")
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := e.session(t, token); !u.IsAdmin() {
		t.Errorf("the last local admin, linked: groups %v", u.Groups)
	}
	e.signIn(t, boss)
	is(t, "the linked last local admin leaves the group", e.repos.SetGroup(ctx, bo.ID, accounts.GroupAdmin, false), accounts.ErrConflict)
	// Signing in there again, still not admin there, changes nothing.
	if u, _, _ := e.signIn(t, accounts.Identity{Subject: "sub-bo", Email: bo.Email}); !e.get(t, u.ID).IsAdmin() {
		t.Error("a sign-in there took the last local admin's group")
	}
}
