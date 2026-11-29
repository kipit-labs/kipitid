package socialtest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/social"
)

// Fixture is a fresh, empty store and how to add a person to it.
type Fixture struct {
	Repo social.Repo
	// NewPerson adds an account and returns its id.
	NewPerson func(name string, v social.Visibility) string
}

// at is a time every adapter stores exactly (whole seconds, UTC).
func at(hour int) time.Time { return time.Date(2026, 11, 20, hour, 0, 0, 0, time.UTC) }

// Run checks a social.Repo against the contract the Service relies on.
func Run(t *testing.T, newRepo func(t *testing.T) Fixture) {
	t.Run("people", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana := fx.NewPerson("Ana", social.VisibilityPublic)
		p, v, err := fx.Repo.GetPerson(ctx, ana)
		if err != nil || p != (social.Person{ID: ana, Name: "Ana"}) || v != social.VisibilityPublic {
			t.Fatalf("GetPerson = %+v, %q, %v", p, v, err)
		}
		if _, _, err := fx.Repo.GetPerson(ctx, "nobody"); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("GetPerson(nobody) = %v, want ErrNotFound", err)
		}
	})

	t.Run("one friendship per pair", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana", social.VisibilityFriends), fx.NewPerson("Bo", social.VisibilityFriends)
		if _, err := fx.Repo.GetFriendship(ctx, ana, bo); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Get before any = %v, want ErrNotFound", err)
		}
		req := social.Friendship{RequesterID: bo, AddresseeID: ana, CreatedAt: at(8)}
		if err := fx.Repo.CreateFriendship(ctx, req); err != nil {
			t.Fatal(err)
		}
		for _, f := range []social.Friendship{req, {RequesterID: ana, AddresseeID: bo, CreatedAt: at(9)}} {
			if err := fx.Repo.CreateFriendship(ctx, f); !errors.Is(err, social.ErrConflict) {
				t.Errorf("Create %s→%s again = %v, want ErrConflict", f.RequesterID, f.AddresseeID, err)
			}
		}
		for _, pair := range [][2]string{{ana, bo}, {bo, ana}} {
			f, err := fx.Repo.GetFriendship(ctx, pair[0], pair[1])
			if err != nil || f.RequesterID != bo || f.AddresseeID != ana || f.Accepted || !f.CreatedAt.Equal(at(8)) {
				t.Errorf("Get(%s, %s) = %+v, %v", pair[0], pair[1], f, err)
			}
		}
	})

	t.Run("accept", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana", social.VisibilityFriends), fx.NewPerson("Bo", social.VisibilityFriends)
		if err := fx.Repo.AcceptFriendship(ctx, bo, ana, at(9)); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Accept with no request = %v, want ErrNotFound", err)
		}
		if err := fx.Repo.CreateFriendship(ctx, social.Friendship{RequesterID: bo, AddresseeID: ana, CreatedAt: at(8)}); err != nil {
			t.Fatal(err)
		}
		if err := fx.Repo.AcceptFriendship(ctx, ana, bo, at(9)); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Accept by the requester's side = %v, want ErrNotFound", err)
		}
		if err := fx.Repo.AcceptFriendship(ctx, bo, ana, at(9)); err != nil {
			t.Fatal(err)
		}
		if err := fx.Repo.AcceptFriendship(ctx, bo, ana, at(10)); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Accept twice = %v, want ErrNotFound", err)
		}
		if f, err := fx.Repo.GetFriendship(ctx, ana, bo); err != nil || !f.Accepted {
			t.Fatalf("after Accept = %+v, %v", f, err)
		}
	})

	t.Run("connections newest first", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana := fx.NewPerson("Ana", social.VisibilityFriends)
		bo, cy, di := fx.NewPerson("Bo", social.VisibilityFriends), fx.NewPerson("Cy", social.VisibilityPublic), fx.NewPerson("Di", social.VisibilityFriends)
		for _, f := range []social.Friendship{
			{RequesterID: bo, AddresseeID: ana, CreatedAt: at(8)},
			{RequesterID: ana, AddresseeID: cy, CreatedAt: at(9)},
			{RequesterID: di, AddresseeID: ana, CreatedAt: at(7)},
			{RequesterID: cy, AddresseeID: di, CreatedAt: at(6)},
		} {
			if err := fx.Repo.CreateFriendship(ctx, f); err != nil {
				t.Fatal(err)
			}
		}
		if err := fx.Repo.AcceptFriendship(ctx, bo, ana, at(10)); err != nil {
			t.Fatal(err)
		}
		cs, err := fx.Repo.ListConnections(ctx, ana)
		want := []social.Connection{
			{Person: social.Person{ID: bo, Name: "Bo"}, Relation: social.RelationFriends, Since: at(10)},
			{Person: social.Person{ID: cy, Name: "Cy"}, Relation: social.RelationOutgoing, Since: at(9)},
			{Person: social.Person{ID: di, Name: "Di"}, Relation: social.RelationIncoming, Since: at(7)},
		}
		if err != nil || len(cs) != len(want) {
			t.Fatalf("ListConnections = %+v, %v", cs, err)
		}
		for i := range want {
			if cs[i].Person != want[i].Person || cs[i].Relation != want[i].Relation || !cs[i].Since.Equal(want[i].Since) {
				t.Errorf("connection %d = %+v, want %+v", i, cs[i], want[i])
			}
		}
		if cs, err := fx.Repo.ListConnections(ctx, fx.NewPerson("Ed", social.VisibilityFriends)); err != nil || len(cs) != 0 {
			t.Errorf("no connections = %+v, %v", cs, err)
		}
	})

	t.Run("delete either way", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana", social.VisibilityFriends), fx.NewPerson("Bo", social.VisibilityFriends)
		if err := fx.Repo.CreateFriendship(ctx, social.Friendship{RequesterID: ana, AddresseeID: bo, CreatedAt: at(8)}); err != nil {
			t.Fatal(err)
		}
		if err := fx.Repo.DeleteFriendship(ctx, bo, ana); err != nil {
			t.Fatal(err)
		}
		if err := fx.Repo.DeleteFriendship(ctx, ana, bo); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Delete twice = %v, want ErrNotFound", err)
		}
		if _, err := fx.Repo.GetFriendship(ctx, ana, bo); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("Get after Delete = %v, want ErrNotFound", err)
		}
	})
}
