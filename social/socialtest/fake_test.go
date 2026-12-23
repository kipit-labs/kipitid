package socialtest_test

import (
	"context"
	"testing"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// The fake passes the contracts it stands in for: as an app's store, which
// says who joined it, and as kipitid's, where everyone has an account.
func TestFake(t *testing.T) {
	joined := func(f *socialtest.Fake, is bool) func(string, social.Visibility) string {
		return func(name string, v social.Visibility) string {
			id := f.AddPerson(name, v)
			f.SetJoined(id, is)
			return id
		}
	}
	t.Run("app", func(t *testing.T) {
		socialtest.Run(t, func(*testing.T) socialtest.Fixture {
			f := socialtest.NewFake()
			return socialtest.Fixture{Repo: f, NewPerson: joined(f, true), NewNotJoined: joined(f, false)}
		})
	})
	t.Run("everyone joined", func(t *testing.T) {
		socialtest.Run(t, func(*testing.T) socialtest.Fixture {
			f := socialtest.NewFake()
			return socialtest.Fixture{Repo: f, NewPerson: f.AddPerson}
		})
	})
	socialtest.RunInteractions(t, func(*testing.T) socialtest.InteractionFixture {
		f := socialtest.NewFake()
		return socialtest.InteractionFixture{Repo: f, NewPerson: f.AddPerson, NewItem: f.AddItem,
			Block: func(a, b string) error {
				return f.CreateBlock(context.Background(), social.Block{BlockerID: a, BlockedID: b})
			}}
	})
}

// An app signs in as a fake person by its own id, changes who sees them and
// whether they joined it; an unknown id stays unknown.
func TestFakePeople(t *testing.T) {
	ctx := context.Background()
	f := socialtest.NewFake()
	const id = "01JDZ0000000000000000000AA"
	f.AddPersonWithID(id, "Ana", social.VisibilityFriends)
	f.SetVisibility(id, social.VisibilityPublic)
	if p, v, err := f.GetPerson(ctx, id); err != nil || p != (social.Person{ID: id, Name: "Ana"}) || v != social.VisibilityPublic {
		t.Fatalf("GetPerson = %+v, %q, %v", p, v, err)
	}
	for _, joined := range []bool{false, true} {
		f.SetJoined(id, joined)
		if p, _, err := f.GetPerson(ctx, id); err != nil || p.Joined == nil || *p.Joined != joined {
			t.Fatalf("GetPerson after SetJoined(%v) = %+v, %v", joined, p, err)
		}
	}
	f.SetJoined("nobody", true)
	f.SetVisibility("nobody", social.VisibilityPublic)
	if _, _, err := f.GetPerson(ctx, "nobody"); err == nil {
		t.Fatal("SetJoined made an unknown person")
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
