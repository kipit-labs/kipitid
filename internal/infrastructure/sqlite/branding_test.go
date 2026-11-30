package sqlite

import (
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Never set, the branding is empty (kipitid's own); set, it is replaced whole.
func TestBranding(t *testing.T) {
	s := newStore(t)
	if b, err := s.GetBranding(ctx); err != nil || b != (domain.Branding{}) {
		t.Fatalf("unset: %+v, %v", b, err)
	}
	for _, want := range []domain.Branding{{Name: "Acme", Accent: "#0b5394", AccentDark: "#6fa8dc"}, {Name: "Acme ID"}} {
		if err := s.SetBranding(ctx, want); err != nil {
			t.Fatal(err)
		}
		if b, err := s.GetBranding(ctx); err != nil || b != want {
			t.Errorf("got %+v, %v; want %+v", b, err, want)
		}
	}
}
