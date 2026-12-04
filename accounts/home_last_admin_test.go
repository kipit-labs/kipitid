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

// A local admin who links to the home provider holds the group through it from their next sign-in there, admin
// already or not: the provider may take it away, so they no longer keep the last admin.
func TestLinkedAdminIsTheProviders(t *testing.T) {
	e, bo, _ := newLinkEnv(t, false, false, false)
	admin, err := e.repos.GetUserByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	linked := accounts.Identity{Subject: "sub-bo", Email: bo.Email, Admin: true}
	if _, _, err := e.svc.LinkHome(ctx, linked, pw, ""); err != nil {
		t.Fatal(err)
	}
	bo = e.get(t, bo.ID)
	is(t, "Bo demotes the last local admin", e.svc.SetGroup(ctx, bo, admin.ID, accounts.GroupAdmin, false), accounts.ErrLastAdmin)
}
