package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var _ domain.SignUpRepository = (*Store)(nil)

type signUpRow struct {
	bun.BaseModel `bun:"table:signups,alias:su"`

	TokenHash    string `bun:"token_hash,pk"`
	Email        string
	Name         string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

func (s *Store) ReplaceSignUp(ctx context.Context, su domain.SignUp) error {
	row := signUpRow{TokenHash: su.TokenHash, Email: su.Email, Name: su.Name, Username: su.Username, PasswordHash: su.PasswordHash,
		CreatedAt: ts(su.CreatedAt), ExpiresAt: ts(su.ExpiresAt)}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().Model((*signUpRow)(nil)).Where("email = ? OR expires_at <= ?", su.Email, now()).Exec(ctx); err != nil {
			return mapErr(err)
		}
		_, err := tx.NewInsert().Model(&row).Exec(ctx)
		return mapErr(err)
	})
}

func (s *Store) ConsumeSignUp(ctx context.Context, tokenHash string) (domain.SignUp, error) {
	var r signUpRow
	// One statement: two clicks on the link can't both find it.
	res, err := s.db.NewDelete().Model(&r).Where("token_hash = ? AND expires_at > ?", tokenHash, now()).Returning("*").Exec(ctx)
	return domain.SignUp{TokenHash: r.TokenHash, Email: r.Email, Name: r.Name, Username: r.Username, PasswordHash: r.PasswordHash, CreatedAt: r.CreatedAt,
		ExpiresAt: r.ExpiresAt}, affected(res, err)
}
