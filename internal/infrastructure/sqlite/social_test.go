package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The friendships store passes the contract every social.Repo does.
func TestSocialRepo(t *testing.T) {
	socialtest.Run(t, func(t *testing.T) socialtest.Fixture {
		s := newStore(t)
		return socialtest.Fixture{Repo: s, NewPerson: func(name string, v social.Visibility) string {
			u, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: name + "@b.c", Name: name, PasswordHash: "h"}, Visibility: v})
			if err != nil {
				t.Fatal(err)
			}
			return u.ID
		}}
	})
}

// Friendship writes under Atomic all land or none do.
func TestAtomic(t *testing.T) {
	s := newStore(t)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	f := social.Friendship{RequesterID: ana.ID, AddresseeID: bo.ID, CreatedAt: time.Now()}
	err := s.Atomic(ctx, func(ctx context.Context) error {
		must(t, s.CreateFriendship(ctx, f))
		if _, err := s.GetFriendship(ctx, ana.ID, bo.ID); err != nil {
			t.Errorf("in the transaction: %v", err)
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("no error")
	}
	is(t, "rolled back", func() error { _, err := s.GetFriendship(ctx, ana.ID, bo.ID); return err }(), social.ErrNotFound)
	must(t, s.Atomic(ctx, func(ctx context.Context) error {
		if err := s.CreateFriendship(ctx, f); err != nil {
			return err
		}
		return s.AcceptFriendship(ctx, ana.ID, bo.ID, time.Now())
	}))
	if got, err := s.GetFriendship(ctx, ana.ID, bo.ID); err != nil || !got.Accepted {
		t.Errorf("committed = %+v, %v", got, err)
	}
}

// The users whose friendships an app imported are kept by app, in the import's transaction, until they are deleted.
func TestFriendshipImports(t *testing.T) {
	s := newStore(t)
	ana, bo, cy := user(t, s, "ana@b.c"), user(t, s, "bo@b.c"), user(t, s, "cy@b.c")
	must(t, s.MarkImported(ctx, "fit", []string{ana.ID}))
	must(t, s.MarkImported(ctx, "fit", []string{ana.ID, bo.ID})) // ana again: kept once
	must(t, s.MarkImported(ctx, "trek", []string{bo.ID}))
	if err := s.Atomic(ctx, func(ctx context.Context) error {
		must(t, s.MarkImported(ctx, "trek", []string{cy.ID}))
		return errors.New("boom")
	}); err == nil {
		t.Fatal("no error")
	}
	if err := s.MarkImported(ctx, "fit", []string{"nobody"}); err == nil {
		t.Error("an unknown user recorded")
	}
	must(t, s.DeleteUser(ctx, bo.ID))
	for client, want := range map[string][]string{"fit": {ana.ID}, "trek": nil, "none": nil} {
		got, err := s.ImportedUsers(ctx, client)
		if err != nil || len(got) != len(want) || len(want) == 1 && !got[want[0]] {
			t.Errorf("%s: %v, %v; want %v", client, got, err, want)
		}
	}
}
