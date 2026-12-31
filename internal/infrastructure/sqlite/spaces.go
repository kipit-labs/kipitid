package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/social/spaces"
)

// The shared spaces, as spaces.Repo. Their events come from the table's triggers (00030_spaces.sql).

var _ spaces.Repo = (*Store)(nil)

type spaceRow struct {
	bun.BaseModel `bun:"table:spaces,alias:sp"`

	ID         string `bun:"id,pk"`
	Name       string
	Kind       spaces.Kind
	Starts     string
	Ends       string
	ArchivedAt *time.Time
	Members    []spaceMemberRow `bun:"rel:has-many,join:id=space_id"`
}

type spaceMemberRow struct {
	bun.BaseModel `bun:"table:space_members,alias:sm"`

	SpaceID  string `bun:"space_id,pk"`
	UserID   string `bun:"user_id,pk"`
	Role     spaces.Role
	Position int
}

func (r spaceRow) domain() spaces.Space {
	out := spaces.Space{ID: r.ID, Name: r.Name, Kind: r.Kind, Starts: r.Starts, Ends: r.Ends, ArchivedAt: r.ArchivedAt,
		Members: make([]spaces.Member, len(r.Members))}
	for i, m := range r.Members {
		out.Members[i] = spaces.Member{PersonID: m.UserID, Role: m.Role}
	}
	return out
}

// selectSpaces selects spaces with their members, into rows.
func selectSpaces(db bun.IDB, rows any) *bun.SelectQuery {
	return db.NewSelect().Model(rows).Relation("Members", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("position") })
}

func (s *Store) GetSpace(ctx context.Context, id string) (spaces.Space, error) {
	var r spaceRow
	err := selectSpaces(s.idb(ctx), &r).Where("sp.id = ?", id).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) PutSpace(ctx context.Context, sp spaces.Space) error {
	return mapErr(s.idb(ctx).RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		row := spaceRow{ID: sp.ID, Name: sp.Name, Kind: sp.Kind, Starts: sp.Starts, Ends: sp.Ends, ArchivedAt: tsp(sp.ArchivedAt)}
		if _, err := tx.NewInsert().Model(&row).On("CONFLICT (id) DO UPDATE").Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*spaceMemberRow)(nil)).Where("space_id = ?", sp.ID).Exec(ctx); err != nil {
			return err
		}
		members := make([]spaceMemberRow, len(sp.Members))
		for i, m := range sp.Members {
			members[i] = spaceMemberRow{SpaceID: sp.ID, UserID: m.PersonID, Role: m.Role, Position: i}
		}
		_, err := tx.NewInsert().Model(&members).Exec(ctx)
		return err
	}))
}

func (s *Store) ChangeSpace(ctx context.Context, id string, change func(context.Context, *spaces.Space) error) error {
	return s.Atomic(ctx, func(ctx context.Context) error {
		sp, err := s.GetSpace(ctx, id)
		if err == nil {
			err = change(ctx, &sp)
		}
		if err != nil {
			return err
		}
		return s.PutSpace(ctx, sp)
	})
}

func (s *Store) DeleteSpace(ctx context.Context, id string) error {
	return affected(s.idb(ctx).NewDelete().Model((*spaceRow)(nil)).Where("sp.id = ?", id).Exec(ctx))
}

// leaveSpaces takes user id, whose account is being deleted, out of every space.
func (s *Store) leaveSpaces(ctx context.Context, id string) error {
	var rows []spaceRow
	err := selectSpaces(s.idb(ctx), &rows).Where("sp.id IN (SELECT space_id FROM space_members WHERE user_id = ?)", id).
		Order("sp.id").Scan(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if left, ok := r.domain().Without(id); ok {
			err = s.PutSpace(ctx, left)
		} else {
			err = s.DeleteSpace(ctx, r.ID)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
