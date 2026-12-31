package people

import (
	"context"
	"reflect"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// An app acts on spaces as one of its users: the rules are the spaces', and nobody acts as an unknown or banned user.
func TestSpaces(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy"} {
		repos.addUser(id, id)
	}
	s, _ := newTestService(repos)
	if _, err := s.AddFriend(ctx, "ana", "bo"); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptFriend(ctx, "bo", "ana"); err != nil {
		t.Fatal(err)
	}
	repos.ban("cy")
	id, err := s.CreateSpace(ctx, "ana", spaces.Space{Name: "Vercors", Kind: spaces.Trip, Members: []spaces.Member{{PersonID: "bo", Role: spaces.Viewer}}})
	if err != nil {
		t.Fatal(err)
	}
	name := "Trip"
	acts := map[string]func(from string) error{
		"create": func(from string) error {
			_, err := s.CreateSpace(ctx, from, spaces.Space{Name: "x", Kind: spaces.Flat, Members: []spaces.Member{{PersonID: "cy", Role: spaces.Viewer}}})
			return err
		},
		"edit":   func(from string) error { return s.EditSpace(ctx, from, id, spaces.Change{Name: &name}) },
		"add":    func(from string) error { return s.SetSpaceMember(ctx, from, id, "bo", spaces.Owner) },
		"remove": func(from string) error { return s.RemoveSpaceMember(ctx, from, id, "ana") },
		"delete": func(from string) error { return s.DeleteSpace(ctx, from, id) },
	}
	for act, do := range acts {
		as := map[string]error{"nobody": ErrUnknownUser, "": ErrUnknownUser, "cy": ErrUserBanned, "bo": spaces.ErrRole}
		if act == "create" {
			as["bo"] = spaces.ErrNotFriend
		}
		for from, want := range as {
			if err := do(from); !domain.IsKind(err, want) {
				t.Errorf("%s as %q = %v, want %v", act, from, err, want)
			}
		}
	}
	for _, act := range []string{"edit", "add", "remove"} { // Ana makes Bo an owner, and leaves
		if err := acts[act]("ana"); err != nil {
			t.Errorf("%s = %v", act, err)
		}
	}
	want := spaces.Space{ID: id, Name: "Trip", Kind: spaces.Trip, Members: []spaces.Member{{PersonID: "bo", Role: spaces.Owner}}}
	if got, err := repos.GetSpace(ctx, id); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("kept %+v, %v; want %+v", got, err, want)
	}
	if err := acts["delete"]("bo"); err != nil {
		t.Error(err)
	}
}

// Only an app that says it knows spaces gets them, in an epoch of its own. A restricted one is told only of the members
// who may sign in to it; of a space with none of them, only its id, so that it lets nobody in from before.
func TestSpacesSync(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo"} {
		repos.snap.Users = append(repos.snap.Users, domain.User{Account: accounts.Account{ID: id}})
	}
	repos.setGroups("ana", "family")
	repos.setGroups("bo", "work")
	member := func(id string) spaces.Member { return spaces.Member{PersonID: id, Role: spaces.Owner} }
	both := spaces.Space{ID: "both", Name: "Both", Kind: spaces.Flat, Members: []spaces.Member{member("bo"), member("ana")}}
	bos := spaces.Space{ID: "bos", Name: "Bo's", Kind: spaces.Trip, Starts: "2027-06-12", Ends: "2027-06-12", Members: []spaces.Member{member("bo")}}
	anas := both
	anas.Members = []spaces.Member{member("ana")}
	repos.snap.Spaces, repos.snap.DeletedSpaces = []spaces.Space{both, bos}, []string{"old"}
	repos.events = []domain.Event{{Seq: 1, Kind: domain.EventUserUpserted, UserID: "ana"},
		{Seq: 2, Kind: domain.EventSpaceUpserted, SpaceID: "both", Space: &both}, {Seq: 3, Kind: domain.EventSpaceUpserted, SpaceID: "bos", Space: &bos},
		{Seq: 4, Kind: domain.EventSpaceDeleted, SpaceID: "old"}}
	s, _ := newTestService(repos, domain.OIDCClient{ID: "open"}, domain.OIDCClient{ID: "home", Restricted: true, AllowedGroups: []string{"family"}})

	epochs := map[string]bool{}
	for _, c := range []struct {
		app    string
		knows  Aware
		spaces []spaces.Space
	}{
		{"open", Aware{}, nil},
		{"open", Aware{Blocks: true}, nil},
		{"open", Aware{Spaces: true}, []spaces.Space{both, bos}},
		{"open", Aware{Blocks: true, Spaces: true}, []spaces.Space{both, bos}},
		{"home", Aware{Blocks: true}, nil},
		{"home", Aware{Blocks: true, Spaces: true}, []spaces.Space{anas, {ID: "bos"}}},
	} {
		snap, err := s.Snapshot(ctx, c.app, c.knows)
		if err != nil || !reflect.DeepEqual(snap.Spaces, c.spaces) || (snap.DeletedSpaces != nil) != c.knows.Spaces {
			t.Errorf("%s, %+v: snapshot %+v, %v, %v; want %+v", c.app, c.knows, snap.Spaces, snap.DeletedSpaces, err, c.spaces)
		}
		ch, err := s.Changes(ctx, c.app, 0, c.knows)
		if err != nil || ch.Epoch != snap.Epoch || epochs[ch.Epoch] {
			t.Errorf("%s, %+v: epoch %q, the snapshot's %q, %v", c.app, c.knows, ch.Epoch, snap.Epoch, err)
		}
		epochs[ch.Epoch] = true
		var told []spaces.Space
		deleted := 0
		for _, e := range ch.Events {
			switch e.Kind {
			case domain.EventSpaceUpserted:
				told = append(told, *e.Space)
			case domain.EventSpaceDeleted:
				deleted++
			}
		}
		if !reflect.DeepEqual(told, c.spaces) || (deleted == 1) != c.knows.Spaces || ch.Events[0].UserID != "ana" {
			t.Errorf("%s, %+v: events %+v", c.app, c.knows, ch.Events)
		}
	}
	if len(both.Members) != 2 || !epochs["e"] {
		t.Errorf("both has %+v; epochs %v, of which the log's own for who knows nothing more", both.Members, epochs)
	}
}
