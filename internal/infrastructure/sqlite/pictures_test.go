package sqlite

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A picture someone has is never deleted; one replaced, removed, never given to anyone or whose account is gone is. The
// apps hear of each change.
func TestPictures(t *testing.T) {
	s := newStore(t)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	cursor := latest(t, s)
	now := time.Now()
	due := func(what string, at time.Time, want ...string) {
		t.Helper()
		got, err := s.DuePictures(ctx, at)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: due %v, %v; want %v", what, got, err, want)
		}
	}

	must(t, s.StalePicture(ctx, "p1", now.Add(time.Hour)))
	must(t, s.StalePicture(ctx, "lost", now.Add(time.Hour)))
	due("being uploaded", now)
	must(t, s.SetPicture(ctx, ana.ID, "p1", "t1"))
	due("p1 is Ana's", now.Add(2*time.Hour), "lost")
	must(t, s.ForgetPicture(ctx, "lost"))
	u, err := s.GetUser(ctx, ana.ID)
	if err != nil || u.Picture != "p1" || u.PictureToken != "t1" {
		t.Errorf("Ana has %q, %q, %v", u.Picture, u.PictureToken, err)
	}
	if name, err := s.PictureByToken(ctx, "t1"); err != nil || name != "p1" {
		t.Errorf("t1 = %q, %v", name, err)
	}

	must(t, s.SetPicture(ctx, ana.ID, "p2", "t2"))
	due("replaced", now.Add(time.Minute), "p1")
	_, err = s.PictureByToken(ctx, "t1")
	is(t, "the old address", err, domain.ErrNotFound)
	_, err = s.PictureByToken(ctx, "")
	is(t, "no token, as Bo has none", err, domain.ErrNotFound)
	must(t, s.SetPicture(ctx, ana.ID, "", ""))
	due("removed", now.Add(time.Minute), "p1", "p2")
	must(t, s.SetPicture(ctx, ana.ID, "", "")) // unchanged
	upserted := seen{domain.EventUserUpserted, ana.ID, "", true}
	got, _ := since(t, s, cursor)
	expect(t, "Ana's three changes", got, upserted, upserted, upserted)

	must(t, s.SetPicture(ctx, bo.ID, "p3", "t3"))
	must(t, s.DeleteUser(ctx, bo.ID))
	due("deleted", now.Add(time.Minute), "p1", "p2", "p3")
	is(t, "someone unknown", s.SetPicture(ctx, "nobody", "p4", "t4"), domain.ErrNotFound)
}
