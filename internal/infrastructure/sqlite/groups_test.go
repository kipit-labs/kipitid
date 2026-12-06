package sqlite

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Shared groups are listed by name with how many are in each; deleting one takes everyone out, so one made again
// under its name is empty, even when someone was put in between.
func TestSharedGroups(t *testing.T) {
	s := newStore(t)
	at := time.Now().UTC().Truncate(time.Microsecond)
	u := user(t, s, "ana@b.c")
	for _, name := range []string{"work", "family"} {
		if err := s.CreateSharedGroup(ctx, name, at); err != nil {
			t.Fatal(err)
		}
	}
	is(t, "a name taken", s.CreateSharedGroup(ctx, "work", at), domain.ErrConflict)
	for _, g := range []string{"family", "chat:user"} {
		if err := s.SetGroup(ctx, u.ID, g, true); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.ListSharedGroups(ctx)
	if err != nil || len(got) != 2 || got[0].Name != "family" || got[0].Members != 1 || !got[0].CreatedAt.Equal(at) || got[1].Members != 0 {
		t.Fatalf("groups = %+v, %v", got, err)
	}
	members := func() []string {
		t.Helper()
		m, err := s.GroupMembers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(m[u.ID])
		return m[u.ID]
	}
	if got := members(); !slices.Equal(got, []string{"chat:user", "family"}) {
		t.Errorf("in %v", got)
	}
	if err := s.DeleteSharedGroup(ctx, "family"); err != nil {
		t.Fatal(err)
	}
	is(t, "one gone", s.DeleteSharedGroup(ctx, "family"), domain.ErrNotFound)
	if got := members(); !slices.Equal(got, []string{"chat:user"}) {
		t.Errorf("once deleted, in %v", got)
	}
	if err := s.SetGroup(ctx, u.ID, "family", true); err != nil { // an admin's click racing the deletion
		t.Fatal(err)
	}
	if err := s.CreateSharedGroup(ctx, "family", at); err != nil {
		t.Fatal(err)
	}
	if got := members(); !slices.Equal(got, []string{"chat:user"}) {
		t.Errorf("made again, in %v", got)
	}
}
