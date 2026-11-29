package socialtest_test

import (
	"context"
	"testing"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The fake passes the contracts it stands in for.
func TestFake(t *testing.T) {
	socialtest.Run(t, func(*testing.T) socialtest.Fixture {
		f := socialtest.NewFake()
		return socialtest.Fixture{Repo: f, NewPerson: f.AddPerson}
	})
	socialtest.RunInteractions(t, func(*testing.T) socialtest.InteractionFixture {
		f := socialtest.NewFake()
		return socialtest.InteractionFixture{Repo: f, NewPerson: f.AddPerson, NewItem: f.AddItem}
	})
}

// An app signs in as a fake person by its own id, and changes who sees them.
func TestFakePeople(t *testing.T) {
	ctx := context.Background()
	f := socialtest.NewFake()
	const id = "01JDZ0000000000000000000AA"
	f.AddPersonWithID(id, "Ana", social.VisibilityFriends)
	f.SetVisibility(id, social.VisibilityPublic)
	if p, v, err := f.GetPerson(ctx, id); err != nil || p != (social.Person{ID: id, Name: "Ana"}) || v != social.VisibilityPublic {
		t.Fatalf("GetPerson = %+v, %q, %v", p, v, err)
	}
}

// A feed shows friends' items they share, never the viewer's own.
func TestInFeed(t *testing.T) {
	var all, ownless int
	for _, c := range socialtest.VisibilityCases {
		if !c.InFeed() {
			continue
		}
		if !c.Visible || c.Relation != social.RelationFriends {
			t.Errorf("in the feed: %+v", c)
		}
		all++
		if c.Item == "" {
			ownless++
		}
	}
	if all != 8 || ownless != 2 {
		t.Errorf("%d cases in the feed, %d without an item visibility; want 8 and 2", all, ownless)
	}
}
