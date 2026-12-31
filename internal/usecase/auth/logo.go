package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	_ "image/jpeg" // a logo may come as a JPEG
	"image/png"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	// ErrInvalidLogo is a file that isn't a PNG or JPEG image.
	ErrInvalidLogo = domain.Coded(domain.ErrInvalid, "invalid_logo", "a logo is a PNG or JPEG image")
	// ErrLogoTooLarge is a logo over MaxLogoBytes, or over 1024 pixels a side.
	ErrLogoTooLarge = domain.Coded(domain.ErrInvalid, "logo_too_large", "a logo is at most 256 KB and 1024×1024")
	// ErrNoLogo is the logo asked for when the instance, or the app, has none.
	ErrNoLogo = domain.Coded(domain.ErrNotFound, "no_logo", "no logo here")
)

const (
	// MaxLogoBytes is the largest logo file taken.
	MaxLogoBytes = 256 << 10
	maxLogoSide  = 1024
	// logoSide is the most a side of the logo kept has: larger ones are shrunk.
	logoSide = 512
)

// SetLogo replaces the instance's logo, for admins.
func (s *Service) SetLogo(ctx context.Context, me domain.User, data []byte) (domain.Branding, error) {
	if !me.IsAdmin() {
		return domain.Branding{}, ErrNotAdmin
	}
	logo, hash, err := CleanLogo(data)
	if err != nil {
		return domain.Branding{}, err
	}
	return s.changeLogo(ctx, me, logo, hash, "logo")
}

// CleanLogo is a logo to keep, a PNG, and its hash. Only a PNG or JPEG goes in, and never as sent: it is decoded,
// shrunk to 512 pixels a side at most and encoded again as a PNG, which drops its metadata and anything else the
// file held.
func CleanLogo(data []byte) ([]byte, string, error) {
	if len(data) > MaxLogoBytes {
		return nil, "", ErrLogoTooLarge
	}
	// The size first, from the header: a small file can claim a huge image.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, "", ErrInvalidLogo
	}
	if cfg.Width > maxLogoSide || cfg.Height > maxLogoSide {
		return nil, "", ErrLogoTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", ErrInvalidLogo
	}
	var out bytes.Buffer
	if err := png.Encode(&out, shrink(img, logoSide)); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(out.Bytes())
	return out.Bytes(), hex.EncodeToString(sum[:8]), nil
}

// RemoveLogo goes back to kipitid's logo, for admins.
func (s *Service) RemoveLogo(ctx context.Context, me domain.User) (domain.Branding, error) {
	if !me.IsAdmin() {
		return domain.Branding{}, ErrNotAdmin
	}
	return s.changeLogo(ctx, me, nil, "", "logo removed")
}

func (s *Service) changeLogo(ctx context.Context, me domain.User, logo []byte, hash, detail string) (domain.Branding, error) {
	if err := s.repos.SetLogo(ctx, logo, hash); err != nil {
		return domain.Branding{}, err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditBrandingChanged, Actor: me.Email, Detail: detail})
	return s.Branding(ctx), nil
}

// Logo is the instance's logo, a PNG, and its hash.
func (s *Service) Logo(ctx context.Context) ([]byte, string, error) {
	logo, err := s.repos.GetLogo(ctx)
	if domain.IsKind(err, domain.ErrNotFound) {
		return nil, "", ErrNoLogo
	}
	return logo, s.Branding(ctx).Logo, err
}

// shrink scales src down to side pixels on its longer side, averaging the pixels each one covers; a smaller image
// stays as it is.
func shrink(src image.Image, side int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= side && h <= side {
		return src
	}
	dw, dh := max(1, w*side/max(w, h)), max(1, h*side/max(w, h))
	dst := image.NewRGBA64(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var r, g, bl, a, n uint64
			for sy := b.Min.Y + y*h/dh; sy < b.Min.Y+(y+1)*h/dh; sy++ {
				for sx := b.Min.X + x*w/dw; sx < b.Min.X+(x+1)*w/dw; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			dst.SetRGBA64(x, y, color.RGBA64{R: uint16(r / n), G: uint16(g / n), B: uint16(bl / n), A: uint16(a / n)})
		}
	}
	return dst
}
