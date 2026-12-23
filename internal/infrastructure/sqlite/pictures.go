package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The pictures' names; the images are in the bucket. A picture replaced, removed or whose account is deleted becomes
// stale by trigger (00027_pictures.sql).

var _ domain.PictureRepository = (*Store)(nil)

type stalePictureRow struct {
	bun.BaseModel `bun:"table:stale_pictures,alias:p"`

	Name string `bun:"name,pk"`
	Due  int64  // unix seconds
}

func (s *Store) StalePicture(ctx context.Context, name string, due time.Time) error {
	_, err := s.db.NewInsert().Model(&stalePictureRow{Name: name, Due: due.Unix()}).Exec(ctx)
	return mapErr(err)
}

func (s *Store) SetPicture(ctx context.Context, userID, name, token string) error {
	return affected(s.db.NewUpdate().Model((*userRow)(nil)).Set("picture = ?, picture_token = ?", name, token).
		Where("id = ?", userID).Exec(ctx))
}

func (s *Store) PictureByToken(ctx context.Context, token string) (string, error) {
	var name string
	err := s.db.NewSelect().Model((*userRow)(nil)).Column("picture").Where("picture_token = ? AND picture_token != ''", token).Scan(ctx, &name)
	return name, mapErr(err)
}

func (s *Store) DuePictures(ctx context.Context, now time.Time) ([]string, error) {
	var names []string
	err := s.db.NewSelect().Model((*stalePictureRow)(nil)).Column("name").Where("due <= ?", now.Unix()).Order("due").Limit(100).
		Scan(ctx, &names)
	return names, mapErr(err)
}

func (s *Store) ForgetPicture(ctx context.Context, name string) error {
	_, err := s.db.NewDelete().Model((*stalePictureRow)(nil)).Where("name = ?", name).Exec(ctx)
	return mapErr(err)
}
