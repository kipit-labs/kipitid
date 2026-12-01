package sqlite

import (
	"errors"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Never set, the branding is empty (kipitid's own); set, it is replaced whole.
func TestBranding(t *testing.T) {
	s := newStore(t)
	if b, err := s.GetBranding(ctx); err != nil || b != (domain.Branding{}) {
		t.Fatalf("unset: %+v, %v", b, err)
	}
	for _, want := range []domain.Branding{
		{Name: "Acme", Accent: "#0b5394", AccentDark: "#6fa8dc", Tint: "#4c566a", Radius: "full", Font: "mono", Density: "compact"},
		{Name: "Acme ID"},
	} {
		if err := s.SetBranding(ctx, want); err != nil {
			t.Fatal(err)
		}
		if b, err := s.GetBranding(ctx); err != nil || b != want {
			t.Errorf("got %+v, %v; want %+v", b, err, want)
		}
	}
}

// The logo is kept apart from the rest: each write leaves the other alone. Removed, there is none.
func TestBrandingLogo(t *testing.T) {
	s := newStore(t)
	if _, err := s.GetLogo(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no logo: %v", err)
	}
	if err := s.SetLogo(ctx, []byte("png"), "h1"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetBranding(ctx, domain.Branding{Name: "Acme", Tint: "#4c566a", Logo: "ignored"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.GetBranding(ctx); b != (domain.Branding{Name: "Acme", Tint: "#4c566a", Logo: "h1"}) {
		t.Errorf("branding %+v", b)
	}
	if png, err := s.GetLogo(ctx); err != nil || string(png) != "png" {
		t.Errorf("logo %q, %v", png, err)
	}
	if err := s.SetLogo(ctx, nil, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.GetBranding(ctx); b != (domain.Branding{Name: "Acme", Tint: "#4c566a"}) {
		t.Errorf("removed: %+v", b)
	}
	if _, err := s.GetLogo(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("removed: %v", err)
	}
}
