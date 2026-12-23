package social_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kipit-labs/kipitid/social"
)

// Ana blocks her friend Fred, who finds her as someone private who isn't his friend.
func TestBlock(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	s := p.svc
	for name, c := range map[string]struct {
		by, who string
		want    error
	}{
		"signed out": {"", p.bo, social.ErrUnauthorized}, "yourself": {p.ana, p.ana, social.ErrSelfBlock}, "nobody": {p.ana, "nobody", social.ErrNotFound},
	} {
		if err := s.Block(ctx, c.by, c.who); !errors.Is(err, c.want) {
			t.Errorf("block %s = %v, want %v", name, err, c.want)
		}
	}
	p.repo.SetVisibility(p.ana, social.VisibilityPublic)
	if err := errors.Join(s.Block(ctx, p.ana, p.friend), s.Block(ctx, p.ana, p.friend)); err != nil {
		t.Fatal(err)
	}

	ana, fred := social.Person{ID: p.ana, Name: "Ana"}, social.Person{ID: p.friend, Name: "Fred"}
	profile := func(viewer, id string, want social.Profile) {
		t.Helper()
		if got, err := s.Profile(ctx, viewer, id); err != nil || got != want {
			t.Errorf("Profile = %+v, %v; want %+v", got, err, want)
		}
	}
	profile(p.ana, p.friend, social.Profile{User: fred, Visibility: social.VisibilityPrivate, Relation: social.RelationBlocked})
	profile(p.friend, p.ana, social.Profile{User: ana, Visibility: social.VisibilityPrivate, Relation: social.RelationNone})
	if blocks, err := s.Blocks(ctx, p.ana); err != nil || len(blocks) != 1 || blocks[0] != fred {
		t.Errorf("Blocks = %+v, %v", blocks, err)
	}

	// His request goes out, and only he sees it; she has to unblock him first.
	if rel, err := s.AddFriend(ctx, p.friend, p.ana); err != nil || rel != social.RelationOutgoing {
		t.Errorf("his request = %q, %v", rel, err)
	}
	profile(p.friend, p.ana, social.Profile{User: ana, Visibility: social.VisibilityPrivate, Relation: social.RelationOutgoing})
	if c, err := s.Connections(ctx, p.ana); err != nil || len(c.Incoming)+len(c.Friends) != 0 {
		t.Errorf("her connections = %+v, %v", c, err)
	}
	if _, err := s.AddFriend(ctx, p.ana, p.friend); !errors.Is(err, social.ErrUnblockFirst) {
		t.Errorf("her request = %v", err)
	}
	if err := s.Unblock(ctx, p.ana, p.friend); err != nil {
		t.Fatal(err)
	}
	profile(p.friend, p.ana, social.Profile{User: ana, Visibility: social.VisibilityPublic, Relation: social.RelationNone, CanView: true})
	if err := s.Unblock(ctx, p.ana, p.friend); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("unblock twice = %v", err)
	}
	if _, err := s.Blocks(ctx, ""); !errors.Is(err, social.ErrUnauthorized) || !errors.Is(s.Unblock(ctx, "", p.bo), social.ErrUnauthorized) {
		t.Error("signed out, blocks answer")
	}
}

// An item hides from both by its owner; from who is tagged on it, it doesn't, and tagging someone blocked is no way in.
func TestCanViewItemBlocked(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	if err := p.svc.Block(ctx, p.cy, p.bo); err != nil { // cy is public
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		viewer string
		item   social.Item
		want   bool
	}{
		{"the blocked person, public", p.bo, social.Item{OwnerID: p.cy, Visibility: social.VisibilityPublic}, false},
		{"who blocked, public", p.cy, social.Item{OwnerID: p.bo, Visibility: social.VisibilityPublic}, false},
		{"signed out, public", "", social.Item{OwnerID: p.cy}, true},
		{"someone else", p.ana, social.Item{OwnerID: p.cy}, true},
		{"both on it", p.bo, social.Item{OwnerID: p.cy, Participants: []string{p.bo}}, true},
		{"through a tagged public person", p.bo, social.Item{OwnerID: p.cy, Visibility: social.VisibilityPublic, Participants: []string{p.maybe}}, false},
		{"only the blocker's tag would show it", p.bo, social.Item{OwnerID: p.friend, Participants: []string{p.cy}}, false},
	} {
		if got, err := p.svc.CanViewItem(ctx, c.viewer, c.item); err != nil || got != c.want {
			t.Errorf("%s: %v, %v; want %v", c.name, got, err, c.want)
		}
	}
	for pair, want := range map[[2]string]bool{{p.bo, p.cy}: true, {p.cy, p.bo}: true, {p.ana, p.cy}: false, {"", p.cy}: false, {p.cy, p.cy}: false} {
		if got, err := p.svc.Blocked(ctx, pair[0], pair[1]); err != nil || got != want {
			t.Errorf("Blocked(%v) = %v, %v", pair, got, err)
		}
	}
}

// What the server knows as hidden, nobody reads.
func TestHiddenIsNeverSent(t *testing.T) {
	b, err := json.Marshal([]social.Relation{social.RelationHidden, social.RelationFriends})
	if err != nil || string(b) != `["none","friends"]` {
		t.Errorf("%s, %v", b, err)
	}
}
