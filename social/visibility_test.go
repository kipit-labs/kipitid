package social_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// CanView agrees with the hand-written table the apps' feed SQL runs too.
func TestVisibilityCases(t *testing.T) {
	if len(socialtest.VisibilityCases) != 3*4*5 {
		t.Fatalf("%d cases, want every owner × item × relation", len(socialtest.VisibilityCases))
	}
	for _, c := range socialtest.VisibilityCases {
		if got := social.CanView(social.EffectiveVisibility(c.Item, c.Owner), c.Relation); got != c.Visible {
			t.Errorf("owner %q, item %q, %s: CanView = %v, want %v", c.Owner, c.Item, c.Relation, got, c.Visible)
		}
	}
}

func TestValid(t *testing.T) {
	for v, want := range map[social.Visibility]bool{"private": true, "friends": true, "public": true, "": false, "all": false} {
		if v.Valid() != want {
			t.Errorf("%q.Valid() = %v", v, !want)
		}
	}
}

// Who sees whose items, by the owner's visibility and the friendship between
// them; a signed-out viewer is "".
func TestServiceCanView(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	cases := []struct {
		name          string
		viewer, owner string
		want          bool
	}{
		{"own private items", p.friend, p.friend, true},
		{"friend's private items", p.ana, p.friend, false},
		{"friend's friends-only items", p.friend, p.ana, true},
		{"pending request", p.maybe, p.ana, false},
		{"stranger's friends-only items", p.cy, p.ana, false},
		{"stranger's public items", p.ana, p.cy, true},
		{"signed out, public", "", p.cy, true},
		{"signed out, friends-only", "", p.ana, false},
		{"unknown owner", p.ana, "nobody", false},
	}
	for _, c := range cases {
		if got, err := p.svc.CanView(ctx, c.viewer, c.owner); err != nil || got != c.want {
			t.Errorf("%s: CanView = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
}

// An item shows by its own visibility, else its owner's, through its owner
// or anyone tagged on it.
func TestCanViewItem(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	cases := []struct {
		name   string
		viewer string
		item   social.Item
		want   bool
	}{
		{"follows a friends-only owner", p.friend, social.Item{OwnerID: p.ana}, true},
		{"made private by its owner", p.friend, social.Item{OwnerID: p.ana, Visibility: social.VisibilityPrivate}, false},
		{"made public by its owner", p.cy, social.Item{OwnerID: p.ana, Visibility: social.VisibilityPublic}, true},
		{"stranger, friends-only", p.cy, social.Item{OwnerID: p.ana}, false},
		{"through a tagged friend", p.friend, social.Item{OwnerID: p.cy, Visibility: social.VisibilityFriends, Participants: []string{p.ana}}, true},
		{"through a tagged public person", "", social.Item{OwnerID: p.friend, Participants: []string{p.ana, p.cy}}, true},
		{"tagged on it", p.ana, social.Item{OwnerID: p.friend, Participants: []string{p.ana}}, true},
		{"nobody tagged lets them", p.bo, social.Item{OwnerID: p.friend, Participants: []string{p.ana}}, false},
		{"unknown owner", p.ana, social.Item{OwnerID: "nobody"}, false},
	}
	for _, c := range cases {
		if got, err := p.svc.CanViewItem(ctx, c.viewer, c.item); err != nil || got != c.want {
			t.Errorf("%s: CanViewItem = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
}

// A profile says how the viewer relates and whether the items show; signed
// out, only a public profile is found.
func TestProfile(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	cases := []struct {
		name       string
		viewer, id string
		want       social.Profile
		wantErr    error
	}{
		{"friend", p.friend, p.ana, social.Profile{User: social.Person{ID: p.ana, Name: "Ana"},
			Visibility: social.VisibilityFriends, Relation: social.RelationFriends, CanView: true}, nil},
		{"asked", p.maybe, p.ana, social.Profile{User: social.Person{ID: p.ana, Name: "Ana"},
			Visibility: social.VisibilityFriends, Relation: social.RelationIncoming}, nil},
		{"self", p.friend, p.friend, social.Profile{User: social.Person{ID: p.friend, Name: "Fred"},
			Visibility: social.VisibilityPrivate, Relation: social.RelationSelf, CanView: true}, nil},
		{"signed out, public", "", p.cy, social.Profile{User: social.Person{ID: p.cy, Name: "Cy"},
			Visibility: social.VisibilityPublic, Relation: social.RelationNone, CanView: true}, nil},
		{"signed out, friends-only", "", p.ana, social.Profile{}, social.ErrNotFound},
		{"unknown", p.ana, "nobody", social.Profile{}, social.ErrNotFound},
	}
	for _, c := range cases {
		got, err := p.svc.Profile(ctx, c.viewer, c.id)
		if got != c.want || !errors.Is(err, c.wantErr) {
			t.Errorf("%s: Profile = %+v, %v; want %+v, %v", c.name, got, err, c.want, c.wantErr)
		}
	}
}

func TestRelationFor(t *testing.T) {
	f := social.Friendship{RequesterID: "a", AddresseeID: "b"}
	accepted := f
	accepted.Accepted = true
	cases := []struct {
		f      social.Friendship
		viewer string
		want   social.Relation
	}{
		{f, "a", social.RelationOutgoing},
		{f, "b", social.RelationIncoming},
		{accepted, "a", social.RelationFriends},
		{accepted, "b", social.RelationFriends},
	}
	for _, c := range cases {
		if got := c.f.RelationFor(c.viewer); got != c.want {
			t.Errorf("%+v for %s = %q, want %q", c.f, c.viewer, got, c.want)
		}
	}
}
