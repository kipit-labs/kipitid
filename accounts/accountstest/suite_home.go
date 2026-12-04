package accountstest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// runLinkFirstRace links many identities of one issuer to one account at once: exactly one goes through, the others
// are ErrConflict, as two links of the account racing must link one. Passing doesn't prove the write atomic; failing
// proves it isn't.
func runLinkFirstRace[U any](t *testing.T, fx Fixture[U]) {
	for round := range 10 {
		a := create(t, fx, fmt.Sprintf("u%d@example.com", round), "U")
		start := make(chan struct{})
		errs := make(chan error, 16)
		var wg sync.WaitGroup
		for n := range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := fx.Repo.LinkFirstIdentity(ctx, accounts.ExternalIdentity{UserID: a.ID, Issuer: fx.Issuer,
					Subject: fmt.Sprintf("s-%d-%d", round, n)})
				errs <- err
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		ok := 0
		for err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, accounts.ErrConflict):
				t.Fatalf("LinkFirstIdentity at once: %v", err)
			}
		}
		if list, err := fx.Repo.ListIdentities(ctx, a.ID); ok != 1 || err != nil || len(list) != 1 {
			t.Fatalf("round %d: %d linked, %d stored, %v", round, ok, len(list), err)
		}
	}
}

// runProviderAdmin checks SetProviderAdmin writes the admin group as the provider says, the last admin's too: the
// provider decides.
func runProviderAdmin[U any](t *testing.T, fx Fixture[U]) {
	a := create(t, fx, "ana@example.com", "Ana", "editors")
	for _, admin := range []bool{true, true, false, false} {
		if err := fx.Repo.SetProviderAdmin(ctx, a.ID, admin); err != nil {
			t.Fatalf("SetProviderAdmin(%v) = %v", admin, err)
		}
		if got := get(t, fx, a.ID); got.IsAdmin() != admin || !slices.Contains(got.Groups, "editors") {
			t.Errorf("after SetProviderAdmin(%v): groups %v", admin, got.Groups)
		}
	}
	is(t, "SetProviderAdmin of nobody", fx.Repo.SetProviderAdmin(ctx, "nobody", true), accounts.ErrNotFound)
}

// runLastOwnAdmin checks the last admin of the app's own stays while admins of the home provider's come and go: the
// provider gives and takes only the admin rows it made (SetProviderAdmin), never one of the app's own.
func runLastOwnAdmin[U any](t *testing.T, fx Fixture[U]) {
	own := create(t, fx, "own@example.com", "Own", accounts.GroupAdmin)
	k := create(t, fx, "k@example.com", "K")
	providerAdmin := func(id string, admin bool) {
		t.Helper()
		is(t, fmt.Sprintf("SetProviderAdmin(%v)", admin), fx.Repo.SetProviderAdmin(ctx, id, admin), nil)
	}
	providerAdmin(k.ID, true)
	is(t, "the last own admin leaving the group", fx.Repo.SetGroup(ctx, own.ID, accounts.GroupAdmin, false), accounts.ErrConflict)
	is(t, "the last own admin deleted", fx.Repo.DeleteUser(ctx, own.ID), accounts.ErrConflict)
	is(t, "the provider's admin deleted, another admin left", fx.Repo.DeleteUser(ctx, k.ID), nil)

	// The provider manages only the admins it made: an admin of the app's own stays one, and the app's, whatever it
	// says, so linking the last own admin keeps them admin.
	al := create(t, fx, "al@example.com", "Al", accounts.GroupAdmin)
	providerAdmin(al.ID, true)
	providerAdmin(own.ID, false)
	isAdmin(t, fx, "an own admin after SetProviderAdmin(false)", own.ID, true)
	is(t, "an own admin leaving, another own left", fx.Repo.SetGroup(ctx, own.ID, accounts.GroupAdmin, false), nil)
	is(t, "the last own admin, after the provider said admin", fx.Repo.SetGroup(ctx, al.ID, accounts.GroupAdmin, false), accounts.ErrConflict)
	providerAdmin(al.ID, false)
	isAdmin(t, fx, "the last own admin after SetProviderAdmin(false)", al.ID, true)

	// Its own admins it gives and takes with no condition, the last admin's too.
	mo := create(t, fx, "mo@example.com", "Mo")
	providerAdmin(mo.ID, true)
	isAdmin(t, fx, "after SetProviderAdmin(true)", mo.ID, true)
	providerAdmin(mo.ID, false)
	isAdmin(t, fx, "after SetProviderAdmin(false)", mo.ID, false)
	// An admin the app makes its own is no longer the provider's to take.
	providerAdmin(mo.ID, true)
	is(t, "SetGroup of the provider's admin", fx.Repo.SetGroup(ctx, mo.ID, accounts.GroupAdmin, true), nil)
	providerAdmin(mo.ID, false)
	isAdmin(t, fx, "an admin the app made its own after SetProviderAdmin(false)", mo.ID, true)
}

// isAdmin checks whether account id is admin.
func isAdmin[U any](t *testing.T, fx Fixture[U], what, id string, want bool) {
	t.Helper()
	if got := get(t, fx, id); got.IsAdmin() != want {
		t.Fatalf("%s: groups %v, want admin %v", what, got.Groups, want)
	}
}

// runLinkOwed checks LinkOwedIdentity links as LinkFirstIdentity does and marks the account owing kipitid a link in
// the same write: a refused link marks nothing.
func runLinkOwed[U any](t *testing.T, fx Fixture[U]) {
	ed := create(t, fx, "ed@example.com", "Ed")
	fi := create(t, fx, "fi@example.com", "Fi")
	i, err := fx.Repo.LinkOwedIdentity(ctx, accounts.ExternalIdentity{UserID: ed.ID, Issuer: fx.Issuer, Subject: "s-ed"})
	if err != nil || i.ID == "" || i.UserID != ed.ID || getIdentity(t, fx, "s-ed").UserID != ed.ID || !get(t, fx, ed.ID).LinkOwed {
		t.Fatalf("LinkOwedIdentity = %+v, %v; owed %v", i, err, get(t, fx, ed.ID).LinkOwed)
	}
	_, err = fx.Repo.LinkOwedIdentity(ctx, accounts.ExternalIdentity{UserID: ed.ID, Issuer: fx.Issuer, Subject: "s-ed2"})
	is(t, "LinkOwedIdentity of an account linked at the issuer", err, accounts.ErrConflict)
	_, err = fx.Repo.LinkOwedIdentity(ctx, accounts.ExternalIdentity{UserID: fi.ID, Issuer: fx.Issuer, Subject: "s-ed"})
	is(t, "LinkOwedIdentity of a linked identity", err, accounts.ErrConflict)
	if get(t, fx, fi.ID).LinkOwed {
		t.Error("a refused LinkOwedIdentity marked the account owing")
	}
}
