package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.BrandingRepository = (*Store)(nil)

type brandingRow struct {
	bun.BaseModel `bun:"table:branding,alias:b"`

	ID         string `bun:"id,pk"`
	Name       string
	Accent     string
	AccentDark string
	Tint       string
	Radius     string
	Font       string
	Density    string
	LogoHash   string
	UpdatedAt  time.Time
}

func (s *Store) GetBranding(ctx context.Context) (domain.Branding, error) {
	var r brandingRow
	err := s.db.NewSelect().Model(&r).Where("id = 'branding'").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Branding{}, nil
	}
	return domain.Branding{Name: r.Name, Accent: r.Accent, AccentDark: r.AccentDark, Tint: r.Tint, Radius: r.Radius, Font: r.Font,
		Density: r.Density, Logo: r.LogoHash}, mapErr(err)
}

func (s *Store) SetBranding(ctx context.Context, b domain.Branding) error {
	row := brandingRow{ID: "branding", Name: b.Name, Accent: b.Accent, AccentDark: b.AccentDark, Tint: b.Tint, Radius: b.Radius, Font: b.Font,
		Density: b.Density, UpdatedAt: now()}
	_, err := s.db.NewInsert().Model(&row).On("CONFLICT (id) DO UPDATE").
		Set(`name = EXCLUDED.name, accent = EXCLUDED.accent, accent_dark = EXCLUDED.accent_dark, tint = EXCLUDED.tint,
			radius = EXCLUDED.radius, font = EXCLUDED.font, density = EXCLUDED.density, updated_at = EXCLUDED.updated_at`).Exec(ctx)
	return mapErr(err)
}

func (s *Store) SetLogo(ctx context.Context, png []byte, hash string) error {
	if png == nil {
		png = []byte{}
	}
	_, err := s.db.NewRaw(`INSERT INTO branding (id, name, accent, accent_dark, logo, logo_hash, updated_at) VALUES ('branding', '', '', '', ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET logo = excluded.logo, logo_hash = excluded.logo_hash, updated_at = excluded.updated_at`, png, hash, now()).Exec(ctx)
	return mapErr(err)
}

func (s *Store) GetLogo(ctx context.Context) ([]byte, error) {
	var png []byte
	err := s.db.NewSelect().Table("branding").Column("logo").Where("id = 'branding' AND logo_hash != ''").Scan(ctx, &png)
	return png, mapErr(err)
}
