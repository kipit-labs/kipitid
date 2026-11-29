package social_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/social"
)

// Whoever may see an item may give it kudos and read or leave comments;
// anyone else finds nothing there.
func TestInteractionsGate(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	in := social.NewInteractions(p.svc, p.repo)
	item := social.Item{ID: p.repo.AddItem(p.ana), OwnerID: p.ana}
	cases := []struct {
		name    string
		viewer  string
		wantErr error // of the writes; reading is open to signed-out viewers who may see it
	}{
		{"the owner", p.ana, nil},
		{"a friend", p.friend, nil},
		{"a stranger", p.cy, social.ErrNotFound},
		{"signed out", "", social.ErrUnauthorized},
	}
	for _, c := range cases {
		if err := in.SetKudos(ctx, c.viewer, item, true); !errors.Is(err, c.wantErr) {
			t.Errorf("%s: SetKudos = %v, want %v", c.name, err, c.wantErr)
		}
		if _, err := in.Comment(ctx, c.viewer, item, "Nice"); !errors.Is(err, c.wantErr) {
			t.Errorf("%s: Comment = %v, want %v", c.name, err, c.wantErr)
		}
		if err := in.DeleteComment(ctx, c.viewer, item, "nothing"); !errors.Is(err, social.ErrNotFound) && !errors.Is(err, c.wantErr) {
			t.Errorf("%s: DeleteComment = %v", c.name, err)
		}
	}
	if _, err := in.Comments(ctx, "", item); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("signed out reads a friends-only item's comments: %v", err)
	}
	public := social.Item{ID: p.repo.AddItem(p.cy), OwnerID: p.cy}
	if cs, err := in.Comments(ctx, "", public); err != nil || len(cs) != 0 {
		t.Errorf("signed out reads a public item's comments: %+v, %v", cs, err)
	}
	got, err := in.Counts(ctx, p.friend, []string{item.ID, public.ID})
	if err != nil || len(got) != 1 || got[item.ID] != (social.Counts{Kudos: 2, Comments: 2, Kudoed: true}) {
		t.Errorf("Counts = %+v, %v", got, err)
	}
}

// A comment is trimmed and bounded; kudos come and go; a comment goes away
// by its author or the item's owner.
func TestKudosAndComments(t *testing.T) {
	ctx := context.Background()
	p := newPeople(t)
	in := social.NewInteractions(p.svc, p.repo)
	item := social.Item{ID: p.repo.AddItem(p.ana), OwnerID: p.ana}

	bodies := []struct {
		body, want string
		wantErr    error
	}{
		{"  ", "", social.ErrCommentEmpty},
		{strings.Repeat("é", social.MaxComment+1), "", social.ErrCommentTooLong},
		{" Strong! ", "Strong!", nil},
		{strings.Repeat("é", social.MaxComment), strings.Repeat("é", social.MaxComment), nil},
	}
	for _, b := range bodies {
		c, err := in.Comment(ctx, p.friend, item, b.body)
		if !errors.Is(err, b.wantErr) || c.Body != b.want {
			t.Errorf("Comment(%.10q) = %+v, %v; want %q, %v", b.body, c, err, b.want, b.wantErr)
		}
		if err == nil && (c.Author != social.Person{ID: p.friend, Name: "Fred"} || c.CreatedAt.IsZero()) {
			t.Errorf("comment = %+v", c)
		}
	}
	mine, _ := in.Comment(ctx, p.ana, item, "Thanks")

	for _, on := range []bool{true, true, false, true} {
		if err := in.SetKudos(ctx, p.friend, item, on); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := in.Counts(ctx, p.friend, []string{item.ID}); c[item.ID] != (social.Counts{Kudos: 1, Comments: 3, Kudoed: true}) {
		t.Errorf("Counts = %+v", c)
	}

	cs, _ := in.Comments(ctx, p.friend, item)
	theirs := cs[0]
	deletes := []struct {
		name    string
		by, id  string
		wantErr error
	}{
		{"a friend deletes the owner's", p.friend, mine.ID, social.ErrNotFound},
		{"the owner deletes a friend's", p.ana, theirs.ID, nil},
		{"the author deletes their own", p.friend, cs[1].ID, nil},
		{"twice", p.ana, theirs.ID, social.ErrNotFound},
	}
	for _, d := range deletes {
		if err := in.DeleteComment(ctx, d.by, item, d.id); !errors.Is(err, d.wantErr) {
			t.Errorf("%s: %v, want %v", d.name, err, d.wantErr)
		}
	}
	other := social.Item{ID: p.repo.AddItem(p.ana), OwnerID: p.ana}
	if err := in.DeleteComment(ctx, p.ana, other, mine.ID); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("a comment through another item: %v", err)
	}
	if cs, err := in.Comments(ctx, p.friend, item); err != nil || len(cs) != 1 || cs[0].ID != mine.ID {
		t.Errorf("comments left = %+v, %v", cs, err)
	}
}
