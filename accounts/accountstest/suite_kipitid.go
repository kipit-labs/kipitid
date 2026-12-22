package accountstest

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// KipitidFixture is an empty store of an app whose home provider is kipitid (Fixture.Issuer): its accounts.Kipitid,
// and Sync, making the person kipitid's sync brings for subject, who never signed in.
type KipitidFixture[U any] struct {
	Fixture[U]
	Kipitid accounts.Kipitid[U]
	Sync    func(t *testing.T, subject, name string) U
	// Pull is the app's sync writing the person of subject, new or not, and its error; Connected whether the store holds
	// the sync's cursor, so the app starts with kipitid only; Ban writes kipitid's ban of account id, as the sync does.
	Pull      func(t *testing.T, subject, name string) error
	Connected func(t *testing.T) bool
	Ban       func(t *testing.T, id string)
}

// RunKipitid checks what the storage methods of every accounts.Kipitid must do, with the Repo they share a store with:
// the Repo the app hands the service, whose DeleteUser takes an account linked to kipitid off the app (leaving).
func RunKipitid[U any](t *testing.T, newRepo func(t *testing.T) KipitidFixture[U]) {
	t.Run("join", func(t *testing.T) { runJoin(t, newRepo(t)) })
	t.Run("hand over", func(t *testing.T) { runHandOver(t, newRepo(t)) })
	t.Run("kipitid's ban", func(t *testing.T) { runKipitidBan(t, newRepo(t)) })
	t.Run("leave kipitid", func(t *testing.T) { runLeaveKipitid(t, newRepo(t)) })
	t.Run("connect again", func(t *testing.T) { runRejoin(t, newRepo(t)) })
	t.Run("leaving keeps the last admin", func(t *testing.T) { runLeaveLastAdmin(t, newRepo(t)) })
}

// runLeaveLastAdmin checks DeleteUser keeps the last admin when it leaves rather than deletes: an admin linked to
// kipitid, the last one, stays; two leaving at once, many times over, one goes. An account not linked goes.
func runLeaveLastAdmin[U any](t *testing.T, fx KipitidFixture[U]) {
	linkedAdmin := func(email, subject string) string {
		t.Helper()
		a := create(t, fx.Fixture, email, "A", accounts.GroupAdmin)
		if _, err := fx.Repo.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: a.ID, Issuer: fx.Issuer, Subject: subject}); err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	is(t, "DeleteUser of nobody", fx.Repo.DeleteUser(ctx, "nobody"), accounts.ErrNotFound)
	plain := create(t, fx.Fixture, "plain@example.com", "P")
	is(t, "an account not linked deleted", fx.Repo.DeleteUser(ctx, plain.ID), nil)
	_, err := fx.Repo.GetUser(ctx, plain.ID)
	is(t, "an account not linked, after deletion", err, accounts.ErrNotFound)

	last := linkedAdmin("last@example.com", "s-last")
	is(t, "the last admin, linked, deleted", fx.Repo.DeleteUser(ctx, last), accounts.ErrConflict)
	isAdmin(t, fx.Fixture, "the last admin, linked, after deletion", last, true)
	for i := range 20 {
		other := linkedAdmin(fmt.Sprintf("o%d@example.com", i), fmt.Sprintf("s-o%d", i))
		ok, conflicts := raceTwo(t, func(id string) error { return fx.Repo.DeleteUser(ctx, id) }, last, other)
		if ok != 1 || conflicts != 1 || len(admins(t, fx.Fixture)) != 1 {
			t.Fatalf("the last two admins, linked, deleted at once: %d went, %d refused, %d admins left", ok, conflicts, len(admins(t, fx.Fixture)))
		}
		last = admins(t, fx.Fixture)[0]
	}
}

func runJoin[U any](t *testing.T, fx KipitidFixture[U]) {
	p, q := fx.Sync(t, "s-p", "P"), fx.Sync(t, "s-q", "Q")
	pa, qa := fx.Account(&p), fx.Account(&q)
	if pa.ID == "" || pa.ID == qa.ID || pa.Email != "" || getIdentity(t, fx.Fixture, "s-p").UserID != pa.ID {
		t.Fatalf("synced = %+v, %+v", pa, qa)
	}
	if n, err := fx.Repo.CountUsers(ctx); err != nil || n != 0 {
		t.Errorf("CountUsers counts who never signed in: %d, %v", n, err)
	}
	if err := fx.Repo.JoinUser(ctx, pa.ID, "p@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := get(t, fx.Fixture, pa.ID); got.Email != "p@example.com" || got.Name != "P" {
		t.Errorf("joined = %+v", got)
	}
	if n, _ := fx.Repo.CountUsers(ctx); n != 1 {
		t.Errorf("CountUsers after a join = %d", n)
	}
	is(t, "joining twice", fx.Repo.JoinUser(ctx, pa.ID, "p2@example.com"), accounts.ErrConflict)
	is(t, "joining with a taken email", fx.Repo.JoinUser(ctx, qa.ID, "p@example.com"), accounts.ErrConflict)
	if got := get(t, fx.Fixture, qa.ID); got.Email != "" {
		t.Errorf("a refused join = %+v", got)
	}
}

func runHandOver[U any](t *testing.T, fx KipitidFixture[U]) {
	bo := create(t, fx.Fixture, "bo@example.com", "Bo")
	ana := create(t, fx.Fixture, "ana@example.com", "Ana")
	person := fx.Sync(t, "s-bo", "Bo at kipitid")
	pid := fx.Account(&person).ID
	if err := fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-bo", Email: "bo@example.com"}); err != nil {
		t.Fatal(err)
	}
	if i := getIdentity(t, fx.Fixture, "s-bo"); i.UserID != bo.ID {
		t.Errorf("the handed over identity = %+v", i)
	}
	_, err := fx.Repo.GetUser(ctx, pid)
	is(t, "the person the account took over", err, accounts.ErrNotFound)
	owes := func(what string, id string, want bool) {
		t.Helper()
		u, err := fx.Repo.GetUser(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		owed, err := fx.Kipitid.OwedLinks(ctx)
		if got := fx.Account(&u).LinkOwed; got != want || err != nil || slices.Contains(owed, id) != want {
			t.Errorf("%s: owes = %v, OwedLinks = %v, %v", what, got, owed, err)
		}
	}
	owes("after a hand over", bo.ID, true)
	is(t, "handing over a linked account", fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-other"}), accounts.ErrConflict)
	is(t, "handing over an identity with an account", fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: ana.ID, Issuer: fx.Issuer, Subject: "s-bo"}), accounts.ErrConflict)
	owes("a refused hand over", ana.ID, false)

	// Someone kipitid's sync didn't bring yet.
	if err := fx.Kipitid.HandOver(ctx, accounts.ExternalIdentity{UserID: ana.ID, Issuer: fx.Issuer, Subject: "s-ana"}); err != nil {
		t.Fatal(err)
	}
	if i := getIdentity(t, fx.Fixture, "s-ana"); i.UserID != ana.ID {
		t.Errorf("a new identity handed over = %+v", i)
	}
	if err := fx.Kipitid.SettleLink(ctx, bo.ID); err != nil {
		t.Fatal(err)
	}
	owes("a settled link", bo.ID, false)
	owes("another account's link", ana.ID, true)
}

// runKipitidBan checks Synced says kipitid's ban of the accounts ListUsers returns, the admin's list, and keeps it apart
// from the app's own (Account.BannedAt), which comes and goes alone.
func runKipitidBan[U any](t *testing.T, fx KipitidFixture[U]) {
	bo := linked(t, fx, "bo@example.com", "s-bo", false)
	linked(t, fx, "ana@example.com", "s-ana", false)
	fx.Ban(t, bo.ID)
	check := func(what string, here bool) {
		t.Helper()
		us, err := fx.Repo.ListUsers(ctx)
		if err != nil || len(us) != 2 {
			t.Fatalf("%s: ListUsers = %d people, %v", what, len(us), err)
		}
		for _, u := range us {
			a := fx.Account(&u)
			if _, there := fx.Kipitid.Synced(u); there != (a.ID == bo.ID) || (a.BannedAt != nil) != (here && a.ID == bo.ID) {
				t.Errorf("%s: %s banned at kipitid = %v, here = %v", what, a.Email, there, a.BannedAt)
			}
		}
	}
	check("banned at kipitid", false)
	now := time.Now().UTC().Truncate(time.Second)
	is(t, "SetBan", fx.Repo.SetBan(ctx, bo.ID, &now, "spam"), nil)
	check("banned at both", true)
	is(t, "SetBan lifting", fx.Repo.SetBan(ctx, bo.ID, nil, ""), nil)
	check("the app's ban lifted", false)
}
