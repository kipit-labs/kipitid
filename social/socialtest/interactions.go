package socialtest

import (
	"context"
	"errors"
	"testing"

	"github.com/kipit-labs/kipitid/social"
)

// InteractionFixture is a fresh, empty store and how to add what kudos and
// comments point to.
type InteractionFixture struct {
	Repo social.InteractionRepo
	// NewPerson adds an account and returns its id.
	NewPerson func(name string, v social.Visibility) string
	// NewItem adds an item owned by ownerID and returns its id.
	NewItem func(ownerID string) string
	// Block has blocker block blocked: the store's CreateBlock.
	Block func(blocker, blocked string) error
}

// RunInteractions checks a social.InteractionRepo against the contract
// Interactions relies on.
func RunInteractions(t *testing.T, newRepo func(t *testing.T) InteractionFixture) {
	t.Run("kudos", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana", social.VisibilityPublic), fx.NewPerson("Bo", social.VisibilityPublic)
		item, other := fx.NewItem(ana), fx.NewItem(ana)
		if c, err := fx.Repo.InteractionCounts(ctx, ana, nil); err != nil || len(c) != 0 {
			t.Fatalf("Counts of no items = %+v, %v", c, err)
		}
		for _, u := range []string{ana, bo, bo} {
			if err := fx.Repo.AddKudos(ctx, item, u, at(8)); err != nil {
				t.Fatalf("AddKudos(%s) = %v", u, err)
			}
		}
		if err := fx.Repo.RemoveKudos(ctx, other, bo); err != nil {
			t.Fatalf("RemoveKudos never given = %v", err)
		}
		c, err := fx.Repo.InteractionCounts(ctx, bo, []string{item, other})
		if err != nil || len(c) != 1 || c[item] != (social.Counts{Kudos: 2, Kudoed: true}) {
			t.Fatalf("Counts = %+v, %v", c, err)
		}
		if err := fx.Repo.RemoveKudos(ctx, item, bo); err != nil {
			t.Fatal(err)
		}
		if c, _ := fx.Repo.InteractionCounts(ctx, bo, []string{item}); c[item] != (social.Counts{Kudos: 1}) {
			t.Fatalf("Counts after RemoveKudos = %+v", c)
		}
	})

	t.Run("comments", func(t *testing.T) {
		ctx := context.Background()
		fx := newRepo(t)
		ana, bo := fx.NewPerson("Ana", social.VisibilityPublic), fx.NewPerson("Bo", social.VisibilityPublic)
		item, other := fx.NewItem(ana), fx.NewItem(bo)
		later, err := fx.Repo.CreateComment(ctx, social.Comment{ItemID: item, Author: social.Person{ID: bo}, Body: "Later", CreatedAt: at(9)})
		if err != nil || later.ID == "" || later.Author != (social.Person{ID: bo, Name: "Bo"}) || later.Body != "Later" || !later.CreatedAt.Equal(at(9)) {
			t.Fatalf("CreateComment = %+v, %v", later, err)
		}
		first, _ := fx.Repo.CreateComment(ctx, social.Comment{ItemID: item, Author: social.Person{ID: ana}, Body: "First", CreatedAt: at(8)})
		if _, err := fx.Repo.CreateComment(ctx, social.Comment{ItemID: other, Author: social.Person{ID: ana}, Body: "Elsewhere", CreatedAt: at(8)}); err != nil {
			t.Fatal(err)
		}

		cs, err := fx.Repo.ListComments(ctx, ana, item)
		if err != nil || len(cs) != 2 || cs[0].ID != first.ID || cs[1].ID != later.ID || cs[0].Author.Name != "Ana" {
			t.Fatalf("ListComments = %+v, %v", cs, err)
		}
		if c, err := fx.Repo.GetComment(ctx, item, first.ID); err != nil || c.ID != first.ID || c.Author.ID != ana {
			t.Fatalf("GetComment = %+v, %v", c, err)
		}
		if _, err := fx.Repo.GetComment(ctx, other, first.ID); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("GetComment on another item = %v, want ErrNotFound", err)
		}
		if c, _ := fx.Repo.InteractionCounts(ctx, ana, []string{item, other}); c[item].Comments != 2 || c[other].Comments != 1 {
			t.Fatalf("Counts = %+v", c)
		}
		if err := fx.Repo.DeleteComment(ctx, first.ID); err != nil {
			t.Fatal(err)
		}
		if err := fx.Repo.DeleteComment(ctx, first.ID); !errors.Is(err, social.ErrNotFound) {
			t.Fatalf("DeleteComment twice = %v, want ErrNotFound", err)
		}
		if cs, _ := fx.Repo.ListComments(ctx, ana, item); len(cs) != 1 || cs[0].ID != later.ID {
			t.Fatalf("after DeleteComment = %+v", cs)
		}
		if cs, err := fx.Repo.ListComments(ctx, ana, fx.NewItem(ana)); err != nil || len(cs) != 0 {
			t.Fatalf("ListComments of an item without = %+v, %v", cs, err)
		}
	})

	t.Run("blocks", func(t *testing.T) { runBlockedInteractions(t, newRepo(t)) })
}
