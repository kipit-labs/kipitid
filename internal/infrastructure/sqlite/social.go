package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// The friendships, as social.Repo: one row per pair, found from either side. Their events come from the table's
// triggers (00004_sync.sql).

var _ social.Repo = (*Store)(nil)

type friendshipRow struct {
	bun.BaseModel `bun:"table:friendships,alias:f"`

	RequesterID string `bun:"requester_id,pk"`
	AddresseeID string `bun:"addressee_id,pk"`
	CreatedAt   time.Time
	AcceptedAt  *time.Time
}

func (r friendshipRow) domain() domain.Friendship {
	return domain.Friendship{Friendship: social.Friendship{RequesterID: r.RequesterID, AddresseeID: r.AddresseeID,
		Accepted: r.AcceptedAt != nil, CreatedAt: r.CreatedAt}, AcceptedAt: r.AcceptedAt}
}

// pair matches the friendship between a and b, either way round: args a, b, b, a.
const pair = "(requester_id = ? AND addressee_id = ?) OR (requester_id = ? AND addressee_id = ?)"

func (s *Store) GetPerson(ctx context.Context, id string) (social.Person, social.Visibility, error) {
	var u userRow
	err := s.idb(ctx).NewSelect().Model(&u).Column("id", "name", "visibility").Where("id = ?", id).Scan(ctx)
	return social.Person{ID: u.ID, Name: u.Name}, u.Visibility, mapErr(err)
}

func (s *Store) GetFriendship(ctx context.Context, a, b string) (social.Friendship, error) {
	var r friendshipRow
	err := s.idb(ctx).NewSelect().Model(&r).Where(pair, a, b, b, a).Scan(ctx)
	return r.domain().Friendship, mapErr(err)
}

func (s *Store) CreateFriendship(ctx context.Context, f social.Friendship) error {
	row := friendshipRow{RequesterID: f.RequesterID, AddresseeID: f.AddresseeID, CreatedAt: ts(f.CreatedAt)}
	_, err := s.idb(ctx).NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) AcceptFriendship(ctx context.Context, requesterID, addresseeID string, at time.Time) error {
	return affected(s.idb(ctx).NewUpdate().Model((*friendshipRow)(nil)).Set("accepted_at = ?", ts(at)).
		Where("requester_id = ? AND addressee_id = ? AND accepted_at IS NULL", requesterID, addresseeID).Exec(ctx))
}

func (s *Store) DeleteFriendship(ctx context.Context, a, b string) error {
	return affected(s.idb(ctx).NewDelete().Model((*friendshipRow)(nil)).Where(pair, a, b, b, a).Exec(ctx))
}

func (s *Store) ListConnections(ctx context.Context, userID string) ([]social.Connection, error) {
	var rows []struct {
		ID         string
		Name       string
		Requester  string
		Accepted   bool
		CreatedAt  time.Time
		AcceptedAt *time.Time
	}
	err := s.idb(ctx).NewRaw(`SELECT u.id, u.name, f.requester_id AS requester, f.accepted_at IS NOT NULL AS accepted,
			f.created_at, f.accepted_at
		FROM friendships AS f JOIN users AS u
			ON u.id = CASE f.requester_id WHEN ? THEN f.addressee_id ELSE f.requester_id END
		WHERE ? IN (f.requester_id, f.addressee_id)
			AND NOT EXISTS (SELECT 1 FROM blocks WHERE blocker_id = ? AND blocked_id = f.requester_id)
		ORDER BY coalesce(f.accepted_at, f.created_at) DESC, u.id`, userID, userID, userID).Scan(ctx, &rows)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]social.Connection, len(rows))
	for i, r := range rows {
		f := social.Friendship{RequesterID: r.Requester, Accepted: r.Accepted}
		since := r.CreatedAt
		if r.AcceptedAt != nil {
			since = *r.AcceptedAt
		}
		out[i] = social.Connection{Person: social.Person{ID: r.ID, Name: r.Name}, Relation: f.RelationFor(userID), Since: since}
	}
	return out, nil
}

type txKey struct{}

// Atomic runs fn in one transaction: the friendship writes fn makes with its ctx all land, or none. fn calls only
// the social.Repo methods: the database has one connection, which the transaction holds.
func (s *Store) Atomic(ctx context.Context, fn func(context.Context) error) error {
	return mapErr(s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	}))
}

// idb is the transaction Atomic runs ctx in, or the database.
func (s *Store) idb(ctx context.Context) bun.IDB {
	if tx, ok := ctx.Value(txKey{}).(bun.Tx); ok {
		return tx
	}
	return s.db
}

// ImportedUsers are the users whose friendships the app clientID imported already.
func (s *Store) ImportedUsers(ctx context.Context, clientID string) (map[string]bool, error) {
	var ids []string
	err := s.idb(ctx).NewSelect().Table("friendship_imports").Column("user_id").Where("client_id = ?", clientID).
		Scan(ctx, &ids)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, mapErr(err)
}

// MarkImported records that the app clientID imported the friendships of users ids; one recorded already stays.
func (s *Store) MarkImported(ctx context.Context, clientID string, ids []string) error {
	for _, id := range ids {
		_, err := s.idb(ctx).NewRaw("INSERT INTO friendship_imports (client_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING",
			clientID, id).Exec(ctx)
		if err != nil {
			return mapErr(err)
		}
	}
	return nil
}
