package sqlite

import (
	"reflect"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
	"github.com/kipit-labs/kipitid/social/spaces/spacestest"
)

// The spaces store passes the contract every spaces.Repo does.
func TestSpacesRepo(t *testing.T) {
	spacestest.Run(t, func(t *testing.T) spacestest.Fixture {
		s := newStore(t)
		return spacestest.Fixture{Repo: s,
			NewPerson:    func(name string) string { return user(t, s, name+"@b.c").ID },
			DeletePerson: func(id string) { must(t, s.DeleteUser(ctx, id)) }}
	})
}

// Each change of a space is one event, with the space whole as it is now; a refused one is none. A snapshot has the
// spaces, and the ids of those deleted.
func TestSpaceEvents(t *testing.T) {
	s := newStore(t)
	admin, ana, bo := user(t, s, "admin@b.c", "admin"), user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	cursor := latest(t, s)
	events := func(what string, want ...domain.Event) {
		t.Helper()
		ch, err := s.Changes(ctx, cursor, 100)
		if err != nil || len(ch.Events) != len(want) {
			t.Fatalf("%s: %+v, %v; want %+v", what, ch.Events, err, want)
		}
		for i, e := range ch.Events {
			e.Seq, e.At = 0, want[i].At
			if !reflect.DeepEqual(e, want[i]) {
				t.Errorf("%s: event %d = %+v, want %+v", what, i, e, want[i])
			}
		}
		cursor = ch.Cursor
	}
	up := func(sp spaces.Space) domain.Event {
		return domain.Event{Kind: domain.EventSpaceUpserted, SpaceID: sp.ID, Space: &sp}
	}

	trip := spaces.Space{ID: "s1", Name: "Vercors", Kind: spaces.Trip, Members: []spaces.Member{{PersonID: ana.ID, Role: spaces.Owner}, {PersonID: bo.ID, Role: spaces.Viewer}}}
	must(t, s.PutSpace(ctx, trip))
	hers := spaces.Space{ID: "s2", Name: "Hers", Kind: spaces.Other, Members: []spaces.Member{{PersonID: ana.ID, Role: spaces.Owner}}}
	must(t, s.PutSpace(ctx, hers))
	events("made", up(trip), up(hers))

	trip.Members[1].Role = spaces.Editor
	must(t, s.PutSpace(ctx, trip)) // only a member changed
	if s.PutSpace(ctx, spaces.Space{ID: "s1", Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "nobody", Role: spaces.Owner}}}) == nil {
		t.Error("someone who isn't there is a member")
	}
	events("changed", up(trip))

	snap, err := s.Snapshot(ctx)
	if err != nil || !reflect.DeepEqual(snap.Spaces, []spaces.Space{trip, hers}) || len(snap.DeletedSpaces) != 0 {
		t.Errorf("snapshot: %+v, %v, %v", snap.Spaces, snap.DeletedSpaces, err)
	}

	// The last admin isn't deleted, nor taken out of their spaces.
	must(t, s.PutSpace(ctx, spaces.Space{ID: "s3", Name: "Admin's", Kind: spaces.Other, Members: []spaces.Member{{PersonID: admin.ID, Role: spaces.Owner}}}))
	is(t, "the last admin", s.DeleteUser(ctx, admin.ID), domain.ErrConflict)
	kept, err := s.GetSpace(ctx, "s3")
	must(t, err)
	events("not deleted", up(kept))

	must(t, s.DeleteUser(ctx, ana.ID))
	trip.Members = []spaces.Member{{PersonID: bo.ID, Role: spaces.Owner}}
	events("ana gone", up(trip), domain.Event{Kind: domain.EventSpaceDeleted, SpaceID: "s2"}, domain.Event{Kind: domain.EventUserDeleted, UserID: ana.ID})
	must(t, s.DeleteSpace(ctx, "s1"))
	is(t, "deleted again", s.DeleteSpace(ctx, "s1"), social.ErrNotFound)
	events("deleted", domain.Event{Kind: domain.EventSpaceDeleted, SpaceID: "s1"})
	if snap, err = s.Snapshot(ctx); err != nil || len(snap.Spaces) != 1 || !reflect.DeepEqual(snap.DeletedSpaces, []string{"s1", "s2"}) {
		t.Errorf("snapshot: %+v, %v, %v", snap.Spaces, snap.DeletedSpaces, err)
	}
}
