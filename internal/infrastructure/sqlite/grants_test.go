package sqlite

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A person has one grant per app, replaced as it grows, listed newest first and gone with them.
func TestGrants(t *testing.T) {
	s := newStore(t)
	ana, bob := user(t, s, "ana@b.c"), user(t, s, "bob@b.c")
	at := time.Now().UTC().Truncate(time.Microsecond)
	_, err := s.GetGrant(ctx, ana.ID, "grafana")
	is(t, "none yet", err, domain.ErrNotFound)
	for _, g := range []domain.Grant{
		{UserID: ana.ID, ClientID: "grafana", Scopes: []string{"openid"}, At: at},
		{UserID: ana.ID, ClientID: "grafana", Scopes: []string{"email", "openid"}, At: at.Add(time.Minute)},
		{UserID: ana.ID, ClientID: "gitea", Scopes: []string{"openid"}, At: at.Add(2 * time.Minute)},
		{UserID: bob.ID, ClientID: "grafana", Scopes: []string{"openid"}, At: at},
	} {
		if err := s.SaveGrant(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	g, err := s.GetGrant(ctx, ana.ID, "grafana")
	if err != nil || !slices.Equal(g.Scopes, []string{"email", "openid"}) || !g.At.Equal(at.Add(time.Minute)) {
		t.Fatalf("replaced grant = %+v, %v", g, err)
	}
	list, err := s.ListGrants(ctx, ana.ID)
	if err != nil || len(list) != 2 || list[0].ClientID != "gitea" || list[1].ClientID != "grafana" {
		t.Fatalf("Ana's grants = %+v, %v", list, err)
	}
	if err := s.DeleteGrant(ctx, ana.ID, "gitea"); err != nil {
		t.Fatal(err)
	}
	is(t, "delete twice", s.DeleteGrant(ctx, ana.ID, "gitea"), domain.ErrNotFound)
	if err := s.DeleteUser(ctx, ana.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := s.ListGrants(ctx, ana.ID); err != nil || len(list) != 0 {
		t.Errorf("a deleted account's grants = %+v, %v", list, err)
	}
	if _, err := s.GetGrant(ctx, bob.ID, "grafana"); err != nil {
		t.Errorf("Bob's grant: %v", err)
	}
}
