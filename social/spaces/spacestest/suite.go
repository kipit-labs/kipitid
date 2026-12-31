package spacestest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// Fixture is a fresh, empty store, how to add a person to it, and how it deletes one's account.
type Fixture struct {
	Repo         spaces.Repo
	NewPerson    func(name string) string
	DeletePerson func(id string)
}

// Run checks a spaces.Repo against the contract the Service relies on.
func Run(t *testing.T, newRepo func(t *testing.T) Fixture) {
	ctx := context.Background()
	archived := time.Date(2027, 6, 20, 8, 0, 0, 0, time.UTC)
	same := func(t *testing.T, what string, r spaces.Repo, want spaces.Space) {
		t.Helper()
		got, err := r.GetSpace(ctx, want.ID)
		if got.ArchivedAt != nil { // the same moment, in whatever zone the store reads it
			at := got.ArchivedAt.UTC()
			got.ArchivedAt = &at
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, %v; want %+v", what, got, err, want)
		}
	}
	gone := func(t *testing.T, what string, err error) {
		t.Helper()
		if !errors.Is(err, social.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", what, err)
		}
	}
	put := func(t *testing.T, r spaces.Repo, s spaces.Space) {
		t.Helper()
		if err := r.PutSpace(ctx, s); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("kept whole", func(t *testing.T) {
		fx := newRepo(t)
		ana, bo, cy := fx.NewPerson("Ana"), fx.NewPerson("Bo"), fx.NewPerson("Cy")
		// Joined in an order that is neither their ids' nor their roles'.
		trip := spaces.Space{ID: "s1", Name: "Vercors", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-14",
			Members: []spaces.Member{{PersonID: cy, Role: spaces.Viewer}, {PersonID: ana, Role: spaces.Owner}, {PersonID: bo, Role: spaces.Editor}}}
		flat := spaces.Space{ID: "s2", Name: "Flat", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: ana, Role: spaces.Owner}}}
		put(t, fx.Repo, trip)
		put(t, fx.Repo, flat)
		same(t, "stored", fx.Repo, trip)

		trip.Name, trip.Kind, trip.Starts, trip.Ends, trip.ArchivedAt = "Before", spaces.Other, "", "", &archived
		trip.Members = []spaces.Member{{PersonID: bo, Role: spaces.Owner}, {PersonID: cy, Role: spaces.Viewer}}
		put(t, fx.Repo, trip)
		same(t, "stored again", fx.Repo, trip)
		same(t, "the other", fx.Repo, flat)
	})

	t.Run("change", func(t *testing.T) {
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana"), fx.NewPerson("Bo")
		s := spaces.Space{ID: "s1", Name: "Flat", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: ana, Role: spaces.Owner}}}
		put(t, fx.Repo, s)
		if err := fx.Repo.ChangeSpace(ctx, "s1", func(ctx context.Context, sp *spaces.Space) error {
			if _, err := fx.Repo.GetFriendship(ctx, ana, bo); !errors.Is(err, social.ErrNotFound) {
				t.Errorf("a friendship read in a change = %v, want ErrNotFound", err)
			}
			sp.Name, sp.Members = "Our flat", append(sp.Members, spaces.Member{PersonID: bo, Role: spaces.Viewer})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		s.Name, s.Members = "Our flat", append(s.Members, spaces.Member{PersonID: bo, Role: spaces.Viewer})
		same(t, "changed", fx.Repo, s)

		if err := fx.Repo.ChangeSpace(ctx, "s1", func(_ context.Context, sp *spaces.Space) error {
			sp.Name, sp.Members[0].Role = "Mine", spaces.Viewer
			return spaces.ErrLastOwner
		}); !errors.Is(err, spaces.ErrLastOwner) {
			t.Errorf("a refused change = %v, want its error", err)
		}
		same(t, "a refused change", fx.Repo, s)
		gone(t, "changing none", fx.Repo.ChangeSpace(ctx, "none", func(context.Context, *spaces.Space) error {
			t.Error("a change of no space ran")
			return nil
		}))
	})

	t.Run("delete", func(t *testing.T) {
		fx := newRepo(t)
		put(t, fx.Repo, spaces.Space{ID: "s1", Name: "Flat", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: fx.NewPerson("Ana"), Role: spaces.Owner}}})
		if err := fx.Repo.DeleteSpace(ctx, "s1"); err != nil {
			t.Fatal(err)
		}
		_, err := fx.Repo.GetSpace(ctx, "s1")
		gone(t, "a deleted space", err)
		gone(t, "deleting it again", fx.Repo.DeleteSpace(ctx, "s1"))
	})

	t.Run("an account goes", func(t *testing.T) {
		fx := newRepo(t)
		ana, bo, cy := fx.NewPerson("Ana"), fx.NewPerson("Bo"), fx.NewPerson("Cy")
		s := spaces.Space{ID: "s1", Name: "Vercors", Kind: spaces.Trip, Members: []spaces.Member{
			{PersonID: ana, Role: spaces.Owner}, {PersonID: cy, Role: spaces.Viewer}, {PersonID: bo, Role: spaces.Editor}}}
		put(t, fx.Repo, s)
		alone := spaces.Space{ID: "s2", Name: "Hers", Kind: spaces.Other, Members: []spaces.Member{{PersonID: ana, Role: spaces.Owner}}}
		put(t, fx.Repo, alone)
		fx.DeletePerson(ana)
		s.Members = []spaces.Member{{PersonID: cy, Role: spaces.Viewer}, {PersonID: bo, Role: spaces.Owner}}
		same(t, "the editor owns it", fx.Repo, s)
		_, err := fx.Repo.GetSpace(ctx, "s2")
		gone(t, "one with nobody left", err)
	})
}
