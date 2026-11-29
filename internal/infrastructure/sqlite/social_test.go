package sqlite

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The friendships store passes the contract every social.Repo does.
func TestSocialRepo(t *testing.T) {
	socialtest.Run(t, func(t *testing.T) socialtest.Fixture {
		s := newStore(t)
		return socialtest.Fixture{Repo: s, NewPerson: func(name string, v social.Visibility) string {
			u, err := s.CreateUser(ctx, domain.User{Email: name + "@b.c", Name: name, PasswordHash: "h", Visibility: v})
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
