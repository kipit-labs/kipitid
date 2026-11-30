package sqlite

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.GrantRepository = (*Store)(nil)

type grantRow struct {
	bun.BaseModel `bun:"table:oidc_grants,alias:g"`

	UserID    string `bun:"user_id,pk"`
	ClientID  string `bun:"client_id,pk"`
	Scopes    string
	GrantedAt time.Time
}

func (r grantRow) domain() domain.Grant {
	return domain.Grant{UserID: r.UserID, ClientID: r.ClientID, Scopes: strings.Fields(r.Scopes), At: r.GrantedAt}
}

func (s *Store) GetGrant(ctx context.Context, userID, clientID string) (domain.Grant, error) {
	var r grantRow
	err := s.db.NewSelect().Model(&r).Where("user_id = ? AND client_id = ?", userID, clientID).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) SaveGrant(ctx context.Context, g domain.Grant) error {
	row := grantRow{UserID: g.UserID, ClientID: g.ClientID, Scopes: strings.Join(g.Scopes, " "), GrantedAt: ts(g.At)}
	_, err := s.db.NewInsert().Model(&row).
		On("CONFLICT (user_id, client_id) DO UPDATE").Set("scopes = EXCLUDED.scopes, granted_at = EXCLUDED.granted_at").Exec(ctx)
	return mapErr(err)
}

func (s *Store) ListGrants(ctx context.Context, userID string) ([]domain.Grant, error) {
	var rows []grantRow
	err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).Order("granted_at DESC", "client_id").Scan(ctx)
	out := make([]domain.Grant, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

// DeleteGrant ends the app's refresh tokens for the person too: they hang off the grant.
func (s *Store) DeleteGrant(ctx context.Context, userID, clientID string) error {
	return mapErr(s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*refreshRow)(nil)).Where("user_id = ? AND client_id = ?", userID, clientID).Exec(ctx); err != nil {
			return err
		}
		return affected(tx.NewDelete().Model((*grantRow)(nil)).Where("user_id = ? AND client_id = ?", userID, clientID).Exec(ctx))
	}))
}
