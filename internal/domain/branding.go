package domain

import "context"

// Branding is how the instance shows itself: its name, and the accent of its light and dark themes (#rrggbb). An
// empty field is kipitid's own.
type Branding struct {
	Name       string `json:"name,omitempty"`
	Accent     string `json:"accent,omitempty"`
	AccentDark string `json:"accentDark,omitempty"`
}

// BrandingRepository keeps the instance's one branding; never set, it is the zero Branding.
type BrandingRepository interface {
	GetBranding(ctx context.Context) (Branding, error)
	SetBranding(ctx context.Context, b Branding) error
}
