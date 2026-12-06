package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.GroupRepository = (*Store)(nil)

type sharedGroupRow struct {
	bun.BaseModel `bun:"table:shared_groups,alias:s"`

	Name      string `bun:"name,pk"`
	CreatedAt time.Time
	Members   int `bun:",scanonly"`
}

func (s *Store) ListSharedGroups(ctx context.Context) ([]domain.SharedGroup, error) {
	var rows []sharedGroupRow
	err := s.db.NewSelect().Model(&rows).Column("name", "created_at").
		ColumnExpr("(SELECT count(*) FROM user_groups AS g WHERE g.name = s.name) AS members").Order("name").Scan(ctx)
	out := make([]domain.SharedGroup, len(rows))
	for i, r := range rows {
		out[i] = domain.SharedGroup{Name: r.Name, CreatedAt: r.CreatedAt, Members: r.Members}
	}
	return out, mapErr(err)
}

func (s *Store) CreateSharedGroup(ctx context.Context, name string, at time.Time) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(&sharedGroupRow{Name: name, CreatedAt: ts(at)}).Exec(ctx); err != nil {
			return mapErr(err)
		}
		// Someone put in a group of that name while it was being deleted.
		return emptyGroup(ctx, tx, name)
	})
}

func (s *Store) DeleteSharedGroup(ctx context.Context, name string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := affected(tx.NewDelete().Model((*sharedGroupRow)(nil)).Where("name = ?", name).Exec(ctx)); err != nil {
			return err
		}
		return emptyGroup(ctx, tx, name)
	})
}

func emptyGroup(ctx context.Context, tx bun.Tx, name string) error {
	_, err := tx.NewDelete().Model((*groupRow)(nil)).Where("name = ?", name).Exec(ctx)
	return mapErr(err)
}

func (s *Store) GroupMembers(ctx context.Context) (map[string][]string, error) {
	var rows []groupRow
	if err := s.db.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return nil, mapErr(err)
	}
	out := map[string][]string{}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], r.Name)
	}
	return out, nil
}
