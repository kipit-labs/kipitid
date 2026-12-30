package auth

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	// ErrInvalidBrandName is a name too long, or not on one line.
	ErrInvalidBrandName = domain.Coded(domain.ErrInvalid, "invalid_brand_name", "the name is at most 40 characters, on one line")
	// ErrInvalidAccent is an accent that isn't a #rrggbb colour.
	ErrInvalidAccent = domain.Coded(domain.ErrInvalid, "invalid_accent", "an accent is a #rrggbb colour")
	// ErrAccentUnreadable is an accent that buttons' text, or the page, would be hard to read against.
	ErrAccentUnreadable = domain.Coded(domain.ErrInvalid, "accent_unreadable", "the accent needs a 4.5:1 contrast with its theme")
	// ErrInvalidTheme is a tint that isn't a #rrggbb colour, or corners, a font or a density that isn't one of the
	// choices.
	ErrInvalidTheme = domain.Coded(domain.ErrInvalid, "invalid_theme", "the tint is a #rrggbb colour; corners, font and density one of their choices")
)

// The theme's choices, the UI's: each one there maps to its CSS.
var (
	radii     = []string{"none", "small", "medium", "large", "full"}
	fonts     = []string{"geist", "system", "serif", "mono"}
	densities = []string{"comfortable", "compact"}
)

const (
	// DefaultBrandName is kipitid's own, for an instance never named.
	DefaultBrandName = "kipitid"
	maxBrandName     = 40
	// minContrast is WCAG AA for text.
	minContrast = 4.5
)

var hexColour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// The colours an accent sits against, in each theme (kipitidy's): the light page and button text are white; the
// dark theme's lightest surface (cards) and button text are near black.
const (
	lightSurface = "#ffffff"
	darkSurface  = "#171717"
)

// Branding is the instance's name and accents; kipitid's own where unset. A storage failure shows kipitid's own:
// a page or an email never waits on it.
func (s *Service) Branding(ctx context.Context) domain.Branding {
	b, err := s.repos.GetBranding(ctx)
	if err != nil {
		s.log.Error("branding unavailable", "err", err)
		return domain.Branding{}
	}
	return b
}

// brandName is the instance's name, kipitid's when unset.
func (s *Service) brandName(ctx context.Context) string {
	if name := s.Branding(ctx).Name; name != "" {
		return name
	}
	return DefaultBrandName
}

// SetBranding replaces the instance's branding (an empty field is kipitid's own), for admins. Each accent must be
// readable in its theme: against the page, and under the buttons' text. Only known values make it in: the UI turns
// them into CSS.
func (s *Service) SetBranding(ctx context.Context, me domain.User, b domain.Branding) (domain.Branding, error) {
	if !me.IsAdmin() {
		return domain.Branding{}, ErrNotAdmin
	}
	b.Name = strings.TrimSpace(b.Name)
	if utf8.RuneCountInString(b.Name) > maxBrandName || strings.ContainsFunc(b.Name, unicode.IsControl) {
		return domain.Branding{}, ErrInvalidBrandName
	}
	for _, a := range []struct {
		accent  *string
		surface string
	}{{&b.Accent, lightSurface}, {&b.AccentDark, darkSurface}} {
		*a.accent = strings.ToLower(strings.TrimSpace(*a.accent))
		if *a.accent == "" {
			continue
		}
		if !hexColour.MatchString(*a.accent) {
			return domain.Branding{}, ErrInvalidAccent
		}
		if contrast(*a.accent, a.surface) < minContrast {
			return domain.Branding{}, ErrAccentUnreadable
		}
	}
	b.Tint = strings.ToLower(strings.TrimSpace(b.Tint))
	if b.Tint != "" && !hexColour.MatchString(b.Tint) {
		return domain.Branding{}, ErrInvalidTheme
	}
	for _, c := range []struct {
		value   string
		choices []string
	}{{b.Radius, radii}, {b.Font, fonts}, {b.Density, densities}} {
		if c.value != "" && !slices.Contains(c.choices, c.value) {
			return domain.Branding{}, ErrInvalidTheme
		}
	}
	if err := s.repos.SetBranding(ctx, b); err != nil {
		return domain.Branding{}, err
	}
	set := slices.DeleteFunc([]string{b.Name, b.Accent, b.AccentDark, b.Tint, b.Radius, b.Font, b.Density}, func(v string) bool { return v == "" })
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditBrandingChanged, Actor: me.Email, Detail: strings.Join(set, " ")})
	return s.Branding(ctx), nil
}

// contrast is WCAG's contrast ratio of two #rrggbb colours.
func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

// luminance is WCAG's relative luminance of a #rrggbb colour.
func luminance(hex string) float64 {
	var l float64
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c := float64(v) / 255
		if c <= 0.04045 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		l += weight * c
	}
	return l
}
