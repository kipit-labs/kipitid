package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/social"
)

// The blocks, as social.BlockRepo. Their events come from the table's triggers (00026_blocks.sql).

type blockRow struct {
	bun.BaseModel `bun:"table:blocks,alias:b"`

	BlockerID string `bun:"blocker_id,pk"`
	BlockedID string `bun:"blocked_id,pk"`
	CreatedAt time.Time
}

func (r blockRow) domain() social.Block {
	return social.Block{BlockerID: r.BlockerID, BlockedID: r.BlockedID, CreatedAt: r.CreatedAt}
}

func (s *Store) CreateBlock(ctx context.Context, b social.Block) error {
	return mapErr(s.idb(ctx).RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*friendshipRow)(nil)).
			Where(pair, b.BlockerID, b.BlockedID, b.BlockedID, b.BlockerID).Exec(ctx); err != nil {
			return err
		}
		row := blockRow{BlockerID: b.BlockerID, BlockedID: b.BlockedID, CreatedAt: ts(b.CreatedAt)}
		_, err := tx.NewInsert().Model(&row).On("CONFLICT DO NOTHING").Exec(ctx)
		return err
	}))
}

func (s *Store) DeleteBlock(ctx context.Context, blockerID, blockedID string) error {
	return mapErr(s.idb(ctx).RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := affected(tx.NewDelete().Model((*blockRow)(nil)).
			Where("blocker_id = ? AND blocked_id = ?", blockerID, blockedID).Exec(ctx)); err != nil {
			return err
		}
		_, err := tx.NewDelete().Model((*friendshipRow)(nil)).
			Where("requester_id = ? AND addressee_id = ? AND accepted_at IS NULL", blockedID, blockerID).Exec(ctx)
		return err
	}))
}

func (s *Store) BlocksBetween(ctx context.Context, a, b string) (aBlocked, bBlocked bool, err error) {
	var blockers []string
	err = s.idb(ctx).NewSelect().Model((*blockRow)(nil)).Column("blocker_id").
		Where("(blocker_id = ? AND blocked_id = ?) OR (blocker_id = ? AND blocked_id = ?)", a, b, b, a).Scan(ctx, &blockers)
	for _, id := range blockers {
		aBlocked, bBlocked = aBlocked || id == a, bBlocked || id == b
	}
	return aBlocked, bBlocked, mapErr(err)
}

func (s *Store) ListBlocks(ctx context.Context, blockerID string) ([]social.Person, error) {
	out := []social.Person{}
	err := s.idb(ctx).NewRaw(`SELECT u.id, u.name FROM blocks AS b JOIN users AS u ON u.id = b.blocked_id
		WHERE b.blocker_id = ? ORDER BY b.created_at DESC, u.id`, blockerID).Scan(ctx, &out)
	return out, mapErr(err)
}
