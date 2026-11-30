package sqlite

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// An address has one sign-up, replaced by the next; a link works once, before it expires; expired ones go with the
// next sign-up.
func TestSignUps(t *testing.T) {
	s := newStore(t)
	created, later := time.Now(), time.Now().Add(time.Hour)
	for _, su := range []domain.SignUp{
		{TokenHash: "first", Email: "zoe@b.c", Name: "Zoé", PasswordHash: "h1", CreatedAt: created, ExpiresAt: later},
		{TokenHash: "second", Email: "zoe@b.c", Name: "Zoé", Username: "zoe", PasswordHash: "h2", CreatedAt: created, ExpiresAt: later},
		{TokenHash: "old", Email: "bo@b.c", CreatedAt: created, ExpiresAt: time.Now().Add(-time.Minute)},
	} {
		if err := s.ReplaceSignUp(ctx, su); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.ConsumeSignUp(ctx, "first")
	is(t, "replaced", err, domain.ErrNotFound)
	_, err = s.ConsumeSignUp(ctx, "old")
	is(t, "expired", err, domain.ErrNotFound)
	su, err := s.ConsumeSignUp(ctx, "second")
	if err != nil || su.Email != "zoe@b.c" || su.Name != "Zoé" || su.Username != "zoe" || su.PasswordHash != "h2" || !su.CreatedAt.Equal(ts(created)) || !su.ExpiresAt.Equal(ts(later)) {
		t.Fatalf("consume = %+v, %v", su, err)
	}
	_, err = s.ConsumeSignUp(ctx, "second")
	is(t, "twice", err, domain.ErrNotFound)

	if err := s.ReplaceSignUp(ctx, domain.SignUp{TokenHash: "cy", Email: "cy@b.c", CreatedAt: created, ExpiresAt: later}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.NewSelect().Table("signups").ColumnExpr("count(*)").Scan(ctx, &left); err != nil || left != 1 {
		t.Errorf("rows left = %d, %v: the expired one stays", left, err)
	}
	is(t, "same token", s.ReplaceSignUp(ctx, domain.SignUp{TokenHash: "cy", Email: "dan@b.c", CreatedAt: created, ExpiresAt: later}), domain.ErrConflict)
}
