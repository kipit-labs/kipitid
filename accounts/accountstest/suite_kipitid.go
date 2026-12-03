package accountstest

import (
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// KipitidFixture is an empty store of an app whose home provider is kipitid (Fixture.Issuer): its accounts.Kipitid,
// and Sync, making the person kipitid's sync brings for subject, who never signed in.
type KipitidFixture[U any] struct {
	Fixture[U]
	Kipitid accounts.Kipitid[U]
	Sync    func(t *testing.T, subject, name string) U
}

// RunKipitid checks what the storage methods of every accounts.Kipitid must do, with the Repo they share a store with.
func RunKipitid[U any](t *testing.T, newRepo func(t *testing.T) KipitidFixture[U]) {
	t.Run("join", func(t *testing.T) { runJoin(t, newRepo(t)) })
	t.Run("hand over", func(t *testing.T) { runHandOver(t, newRepo(t)) })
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
	if err := fx.Kipitid.JoinUser(ctx, pa.ID, "p@example.com"); err != nil {
		t.Fatal(err)
	}
	if got := get(t, fx.Fixture, pa.ID); got.Email != "p@example.com" || got.Name != "P" {
		t.Errorf("joined = %+v", got)
	}
	if n, _ := fx.Repo.CountUsers(ctx); n != 1 {
		t.Errorf("CountUsers after a join = %d", n)
	}
	is(t, "joining twice", fx.Kipitid.JoinUser(ctx, pa.ID, "p2@example.com"), accounts.ErrConflict)
	is(t, "joining with a taken email", fx.Kipitid.JoinUser(ctx, qa.ID, "p@example.com"), accounts.ErrConflict)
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
		if _, _, got := fx.Kipitid.Synced(u); got != want || err != nil || slices.Contains(owed, id) != want {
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
