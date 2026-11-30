package domain

import "context"

// Branding is how the instance shows itself: its name, the accent of its light and dark themes (#rrggbb), and its
// logo, by the hash of its PNG (which versions its URL). An empty field is kipitid's own.
type Branding struct {
	Name       string `json:"name,omitempty"`
	Accent     string `json:"accent,omitempty"`
	AccentDark string `json:"accentDark,omitempty"`
	Logo       string `json:"logo,omitempty"`
}

// BrandingRepository keeps the instance's one branding; never set, it is the zero Branding. SetBranding leaves the
// logo as it is, SetLogo the rest.
type BrandingRepository interface {
	GetBranding(ctx context.Context) (Branding, error)
	SetBranding(ctx context.Context, b Branding) error
	// SetLogo replaces the logo (a PNG, and its hash); an empty one removes it.
	SetLogo(ctx context.Context, png []byte, hash string) error
	// GetLogo is the logo's PNG, ErrNotFound without one.
	GetLogo(ctx context.Context) ([]byte, error)
}
