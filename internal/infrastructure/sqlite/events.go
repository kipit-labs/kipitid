package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// The event log (00004_sync.sql): users, friendships, blocks and spaces write theirs by trigger, sign-outs here.

var _ domain.EventRepository = (*Store)(nil)

// epochKind is the event that starts an epoch: the apps' cursors may name it, they never see it.
const epochKind = "epoch"

type eventRow struct {
	bun.BaseModel `bun:"table:events,alias:e"`

	Seq       int64 `bun:"seq,pk"`
	Kind      domain.EventKind
	UserID    string
	OtherID   string
	SessionID string
	SpaceID   string
}

// appendEvent writes an event in tx, the transaction of the change it records.
func appendEvent(ctx context.Context, tx bun.IDB, kind domain.EventKind, userID, sessionID string) error {
	_, err := tx.NewRaw("INSERT INTO events (seq, kind, user_id, session_id) SELECT seq, ?, ?, ? FROM next_seq", kind, userID,
		sessionID).Exec(ctx)
	return err
}

// revoke deletes the sessions q matches (one user's), and writes user.sessions_revoked: for one session (one), when
// it deleted it, naming it so the apps end only what signed in from it; for all of userID's sessions but one (one
// false), always, even when none was left to delete: an app session outlives the kipitid session that signed it in
// running out, and a password reset must still end it. The refresh tokens signed in from what ended end too: for all
// of userID's sessions, those of every session but the one left, expired ones included.
func (s *Store) revoke(ctx context.Context, one bool, userID string, q func(bun.IDB) *bun.DeleteQuery) (deleted bool, err error) {
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var gone []sessionRow
		if err := q(tx).Returning("user_id, id").Scan(ctx, &gone); err != nil {
			return err
		}
		refresh := tx.NewDelete().Model((*refreshRow)(nil))
		switch {
		case !one:
			refresh.Where("user_id = ? AND session_id NOT IN (SELECT id FROM sessions WHERE user_id = ?)", userID, userID)
		case len(gone) > 0:
			refresh.Where("session_id = ?", gone[0].ID)
		default:
			refresh = nil
		}
		if refresh != nil {
			if _, err := refresh.Exec(ctx); err != nil {
				return err
			}
		}
		deleted = len(gone) > 0
		sid := ""
		switch {
		case one && !deleted:
			return nil
		case one:
			userID, sid = gone[0].UserID, gone[0].ID
		}
		if _, err := tx.NewUpdate().Model((*userRow)(nil)).Set("sessions_revoked_at = ?", now()).Where("id = ?", userID).
			Exec(ctx); err != nil {
			return err
		}
		return appendEvent(ctx, tx, domain.EventSessionsRevoked, userID, sid)
	})
	return deleted, mapErr(err)
}

func (s *Store) epoch(ctx context.Context, db bun.IDB) (string, error) {
	var id string
	err := db.NewSelect().Table("epochs").Column("id").Order("started_at DESC").Limit(1).Scan(ctx, &id)
	return id, err
}

func (s *Store) LatestSeq(ctx context.Context) (int64, error) {
	var seq int64
	err := s.db.NewSelect().Table("events").ColumnExpr("max(seq)").Scan(ctx, &seq)
	return seq, mapErr(err)
}

func (s *Store) Changes(ctx context.Context, after int64, limit int) (domain.Changes, error) {
	ch := domain.Changes{Cursor: after}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var err error
		if ch.Epoch, err = s.epoch(ctx, tx); err != nil {
			return err
		}
		var oldest int64
		if err := tx.NewSelect().Table("events").ColumnExpr("min(seq)").Scan(ctx, &oldest); err != nil {
			return err
		}
		if n, err := tx.NewSelect().Table("events").Where("seq = ?", after).Count(ctx); err != nil || n == 0 {
			switch {
			case err != nil:
				return err
			case after < oldest:
				return domain.ErrCursorPruned
			}
			return domain.ErrCursorUnknown
		}
		var rows []eventRow
		if err := tx.NewSelect().Model(&rows).Where("seq > ?", after).Order("seq").Limit(limit + 1).Scan(ctx); err != nil {
			return err
		}
		if ch.More = len(rows) > limit; ch.More {
			rows = rows[:limit]
		}
		for _, r := range rows {
			ch.Cursor = r.Seq
			if r.Kind == epochKind {
				continue
			}
			e, err := s.current(ctx, tx, r)
			if err != nil {
				return err
			}
			ch.Events = append(ch.Events, e)
		}
		return nil
	})
	return ch, mapErr(err)
}

// current is the event with the row it is about as it is now; none once it is gone.
func (s *Store) current(ctx context.Context, tx bun.Tx, r eventRow) (domain.Event, error) {
	e := domain.Event{Seq: r.Seq, At: time.UnixMicro(r.Seq).UTC(), Kind: r.Kind, UserID: r.UserID, OtherID: r.OtherID,
		SessionID: r.SessionID, SpaceID: r.SpaceID}
	switch r.Kind {
	case domain.EventFriendshipUpserted, domain.EventFriendshipDeleted:
		var f friendshipRow
		err := tx.NewSelect().Model(&f).Where(pair, r.UserID, r.OtherID, r.OtherID, r.UserID).Scan(ctx)
		if err == nil {
			d := f.domain()
			e.Friendship = &d
		}
		return e, ignoreNoRows(err)
	case domain.EventBlockUpserted, domain.EventBlockDeleted:
		var b blockRow
		err := tx.NewSelect().Model(&b).Where("blocker_id = ? AND blocked_id = ?", r.UserID, r.OtherID).Scan(ctx)
		if err == nil {
			d := b.domain()
			e.Block = &d
		}
		return e, ignoreNoRows(err)
	case domain.EventSpaceUpserted, domain.EventSpaceDeleted:
		var sp spaceRow
		err := selectSpaces(tx, &sp).Where("sp.id = ?", r.SpaceID).Scan(ctx)
		if err == nil {
			d := sp.domain()
			e.Space = &d
		}
		return e, ignoreNoRows(err)
	default:
		var u userRow
		err := tx.NewSelect().Model(&u).Where("u.id = ?", r.UserID).Scan(ctx)
		if err == nil {
			d := u.domain()
			e.User = &d
		}
		return e, ignoreNoRows(err)
	}
}

func ignoreNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (s *Store) Snapshot(ctx context.Context) (domain.Snapshot, error) {
	var snap domain.Snapshot
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var err error
		if snap.Epoch, err = s.epoch(ctx, tx); err != nil {
			return err
		}
		if err := tx.NewSelect().Table("events").ColumnExpr("max(seq)").Scan(ctx, &snap.Cursor); err != nil {
			return err
		}
		var users []userRow
		if err := tx.NewSelect().Model(&users).Order("u.id").Scan(ctx); err != nil {
			return err
		}
		var friendships []friendshipRow
		if err := tx.NewSelect().Model(&friendships).Order("requester_id", "addressee_id").Scan(ctx); err != nil {
			return err
		}
		var blocks []blockRow
		if err := tx.NewSelect().Model(&blocks).Order("blocker_id", "blocked_id").Scan(ctx); err != nil {
			return err
		}
		snap.Deleted = []string{}
		if err := tx.NewSelect().Table("deleted_users").Column("id").Order("id").Scan(ctx, &snap.Deleted); err != nil {
			return err
		}
		var sps []spaceRow
		if err := selectSpaces(tx, &sps).Order("sp.id").Scan(ctx); err != nil {
			return err
		}
		snap.DeletedSpaces = []string{}
		if err := tx.NewSelect().Table("deleted_spaces").Column("id").Order("id").Scan(ctx, &snap.DeletedSpaces); err != nil {
			return err
		}
		snap.Users, snap.Friendships = make([]domain.User, len(users)), make([]domain.Friendship, len(friendships))
		for i, u := range users {
			snap.Users[i] = u.domain()
		}
		for i, f := range friendships {
			snap.Friendships[i] = f.domain()
		}
		snap.Blocks = make([]social.Block, len(blocks))
		for i, b := range blocks {
			snap.Blocks[i] = b.domain()
		}
		snap.Spaces = make([]spaces.Space, len(sps))
		for i, sp := range sps {
			snap.Spaces[i] = sp.domain()
		}
		return nil
	})
	return snap, mapErr(err)
}

func (s *Store) PruneEvents(ctx context.Context, before time.Time) error {
	_, err := s.db.NewDelete().Model((*eventRow)(nil)).
		Where("seq < ? AND seq < (SELECT max(seq) FROM events)", before.UnixMicro()).Exec(ctx)
	return mapErr(err)
}

func (s *Store) NewEpoch(ctx context.Context) error {
	return mapErr(s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := appendEvent(ctx, tx, epochKind, "", ""); err != nil {
			return err
		}
		_, err := tx.NewRaw("INSERT INTO epochs (id, started_at) SELECT lower(hex(randomblob(16))), max(seq) FROM events").Exec(ctx)
		return err
	}))
}
