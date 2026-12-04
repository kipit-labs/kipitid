package sqlite

import (
	"context"
	"database/sql"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The accounts module's writes for an app's home provider. kipitid has none (it is the provider), but its store
// passes the contract every app's does.

// SetProviderAdmin writes the admin group as the home provider says, with no last-admin condition, for the rows it
// gave (by_provider) only: an admin of the app's own stays one, and the app's.
func (s *Store) SetProviderAdmin(ctx context.Context, id string, admin bool) error {
	var res sql.Result
	var err error
	if admin {
		res, err = s.db.NewRaw(`INSERT INTO user_groups (user_id, name, by_provider) SELECT id, ?, 1 FROM users WHERE id = ?
			ON CONFLICT DO NOTHING`, domain.GroupAdmin, id).Exec(ctx)
	} else {
		res, err = s.db.NewRaw(`DELETE FROM user_groups WHERE user_id = ? AND name = ? AND by_provider = 1`, id, domain.GroupAdmin).Exec(ctx)
	}
	return s.unchanged(ctx, res, err, id, func(domain.User) bool { return false })
}

// JoinUser gives a person the home provider's sync made, with no email, theirs; ErrConflict once they have one.
func (s *Store) JoinUser(ctx context.Context, id, email string) error {
	res, err := s.db.NewUpdate().Model((*userRow)(nil)).Set("email = ?", email).Where("u.id = ? AND u.email = ''", id).Exec(ctx)
	return s.unchanged(ctx, res, err, id, func(domain.User) bool { return true })
}
