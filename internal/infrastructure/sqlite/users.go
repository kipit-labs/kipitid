package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	n, err := s.db.NewSelect().Model((*userRow)(nil)).Count(ctx)
	return n, mapErr(err)
}

func (s *Store) CreateUser(ctx context.Context, u domain.User) (domain.User, error) {
	var created domain.User
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) (err error) {
		created, err = createUser(ctx, tx, u)
		return err
	})
	return created, err
}

// createUser inserts u and its groups; tx is the caller's transaction.
func createUser(ctx context.Context, tx bun.Tx, u domain.User) (domain.User, error) {
	u.ID, u.CreatedAt = ids.New(), now()
	if u.Unit == "" {
		u.Unit = domain.UnitKg
	}
	if u.Visibility == "" {
		u.Visibility = "friends"
	}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	row := newUserRow(u)
	if _, err := tx.NewInsert().Model(&row).Exec(ctx); err != nil {
		return domain.User{}, mapErr(err)
	}
	for _, g := range u.Groups {
		if _, err := tx.NewInsert().Model(&groupRow{UserID: u.ID, Name: g}).Exec(ctx); err != nil {
			return domain.User{}, mapErr(err)
		}
	}
	return u, nil
}

// users selects into model with the groups of each user.
func (s *Store) users(model any) *bun.SelectQuery {
	return s.db.NewSelect().Model(model).Relation("Groups", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Order("g.name")
	})
}

func (s *Store) GetUser(ctx context.Context, id string) (domain.User, error) {
	var u userRow
	err := s.users(&u).Where("u.id = ?", id).Scan(ctx)
	return u.domain(), mapErr(err)
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	var u userRow
	err := s.users(&u).Where("u.email = ?", email).Scan(ctx)
	return u.domain(), mapErr(err)
}

func (s *Store) UpdateProfile(ctx context.Context, u domain.User) error {
	row := newUserRow(u)
	return affected(s.db.NewUpdate().Model(&row).Column("name", "language", "unit", "visibility").WherePK().Exec(ctx))
}

func (s *Store) UpdatePassword(ctx context.Context, id, hash string) error {
	return affected(s.db.NewUpdate().Model((*userRow)(nil)).Set("password_hash = ?", hash).Where("id = ?", id).Exec(ctx))
}

func (s *Store) ListUsers(ctx context.Context) ([]domain.User, error) {
	var rows []userRow
	if err := s.users(&rows).OrderExpr("lower(u.name), u.id").Scan(ctx); err != nil {
		return nil, mapErr(err)
	}
	out := make([]domain.User, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, nil
}

func (s *Store) SetGroup(ctx context.Context, id, group string, member bool) error {
	if _, err := s.GetUser(ctx, id); err != nil {
		return err
	}
	if member {
		_, err := s.db.NewInsert().Model(&groupRow{UserID: id, Name: group}).On("CONFLICT DO NOTHING").Exec(ctx)
		return mapErr(err)
	}
	_, err := s.db.NewDelete().Model((*groupRow)(nil)).Where("user_id = ? AND name = ?", id, group).Exec(ctx)
	return mapErr(err)
}

func (s *Store) SetBan(ctx context.Context, id string, at *time.Time, reason string) error {
	if at != nil {
		t := ts(*at)
		at = &t
	}
	return affected(s.db.NewUpdate().Model((*userRow)(nil)).Set("banned_at = ?, ban_reason = ?", at, reason).Where("id = ?", id).Exec(ctx))
}

// DeleteUser removes the account; every table with a user column cascades.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	return affected(s.db.NewDelete().Model((*userRow)(nil)).Where("id = ?", id).Exec(ctx))
}
