package sqlite

import (
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A person the home provider's sync made has no email until they join; a join happens once, with an email no other
// account has.
func TestJoinUser(t *testing.T) {
	s := newStore(t)
	user(t, s, "ana@example.com")
	p := user(t, s, "")
	for _, tc := range []struct {
		name, id, email string
		want            error
	}{
		{"an email taken", p.ID, "ana@example.com", domain.ErrConflict},
		{"nobody", "nobody", "p@example.com", domain.ErrNotFound},
		{"the person", p.ID, "p@example.com", nil},
		{"joined already", p.ID, "p2@example.com", domain.ErrConflict},
	} {
		if err := s.JoinUser(ctx, tc.id, tc.email); (tc.want == nil) != (err == nil) || tc.want != nil && !domain.IsKind(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}
	if got, err := s.GetUser(ctx, p.ID); err != nil || got.Email != "p@example.com" {
		t.Errorf("joined = %+v, %v", got, err)
	}
}
