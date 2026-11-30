package sqlite

import (
	"cmp"
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.RefreshTokenRepository = (*Store)(nil)

type refreshRow struct {
	bun.BaseModel `bun:"table:refresh_tokens,alias:rt"`

	ID        string `bun:"id,pk"`
	TokenHash string
	Family    string
	UserID    string
	ClientID  string
	SessionID string
	Scopes    string
	AMR       string `bun:"amr"`
	AuthTime  time.Time
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
}

func (r refreshRow) domain() domain.RefreshToken {
	return domain.RefreshToken{ID: r.ID, TokenHash: r.TokenHash, Family: r.Family, UserID: r.UserID, ClientID: r.ClientID,
		SessionID: r.SessionID, Scopes: strings.Fields(r.Scopes), AMR: strings.Fields(r.AMR), AuthTime: r.AuthTime,
		CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt}
}

func refreshRowOf(t domain.RefreshToken) refreshRow {
	return refreshRow{ID: t.ID, TokenHash: t.TokenHash, Family: t.Family, UserID: t.UserID, ClientID: t.ClientID, SessionID: t.SessionID,
		Scopes: strings.Join(t.Scopes, " "), AMR: strings.Join(t.AMR, " "), AuthTime: ts(t.AuthTime), CreatedAt: ts(t.CreatedAt),
		ExpiresAt: ts(t.ExpiresAt)}
}

func (s *Store) CreateRefreshToken(ctx context.Context, t domain.RefreshToken) error {
	return mapErr(s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// One transaction on the one connection: a sign-out (revoke) runs before it, or after and finds the token.
		found, err := tx.NewSelect().Model((*sessionRow)(nil)).Where("id = ?", t.SessionID).Exists(ctx)
		if err != nil || !found {
			return cmp.Or(err, domain.ErrNotFound)
		}
		row := refreshRowOf(t)
		_, err = tx.NewInsert().Model(&row).Exec(ctx)
		return err
	}))
}

func (s *Store) GetRefreshToken(ctx context.Context, tokenHash string) (domain.RefreshToken, error) {
	var r refreshRow
	err := s.db.NewSelect().Model(&r).Where("token_hash = ?", tokenHash).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) RotateRefreshToken(ctx context.Context, oldID string, at time.Time, next domain.RefreshToken) error {
	return mapErr(s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// The condition makes the swap once: a second use finds the token used and changes nothing.
		if err := affected(tx.NewUpdate().Model((*refreshRow)(nil)).Set("used_at = ?", ts(at)).
			Where("id = ? AND used_at IS NULL", oldID).Exec(ctx)); err != nil {
			return err
		}
		row := refreshRowOf(next)
		_, err := tx.NewInsert().Model(&row).Exec(ctx)
		return err
	}))
}

func (s *Store) DeleteRefreshFamily(ctx context.Context, clientID, family string) error {
	_, err := s.db.NewDelete().Model((*refreshRow)(nil)).Where("client_id = ? AND family = ?", clientID, family).Exec(ctx)
	return mapErr(err)
}

func (s *Store) DeleteExpiredRefreshTokens(ctx context.Context, at time.Time) error {
	_, err := s.db.NewDelete().Model((*refreshRow)(nil)).Where("expires_at <= ?", ts(at)).Exec(ctx)
	return mapErr(err)
}
