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
	UpdatedAt  time.Time
}

func (s *Store) GetBranding(ctx context.Context) (domain.Branding, error) {
	var r brandingRow
	err := s.db.NewSelect().Model(&r).Where("id = 'branding'").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Branding{}, nil
	}
	return domain.Branding{Name: r.Name, Accent: r.Accent, AccentDark: r.AccentDark}, mapErr(err)
}

func (s *Store) SetBranding(ctx context.Context, b domain.Branding) error {
	row := brandingRow{ID: "branding", Name: b.Name, Accent: b.Accent, AccentDark: b.AccentDark, UpdatedAt: now()}
	_, err := s.db.NewInsert().Model(&row).On("CONFLICT (id) DO UPDATE").
		Set("name = EXCLUDED.name, accent = EXCLUDED.accent, accent_dark = EXCLUDED.accent_dark, updated_at = EXCLUDED.updated_at").Exec(ctx)
	return mapErr(err)
}
