package sqlite

import (
	"context"
	"strings"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func (s *Store) CreateSession(ctx context.Context, sess domain.Session) error {
	row := sessionRow{ID: sess.ID, TokenHash: sess.TokenHash, UserID: sess.UserID, UserAgent: sess.UserAgent, IP: sess.IP,
		CreatedAt: ts(sess.CreatedAt), LastUsedAt: ts(sess.LastUsedAt), ExpiresAt: ts(sess.ExpiresAt),
		AMR: strings.Join(sess.AMR, " "), MFAAt: tsp(sess.MFAAt), IDToken: sess.IDToken, SID: sess.SID, Admin: sess.Admin}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) GetSession(ctx context.Context, tokenHash string) (domain.Session, error) {
	var r sessionRow
	err := s.db.NewSelect().Model(&r).Where("token_hash = ? AND expires_at > ?", tokenHash, now()).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) GetSessionByID(ctx context.Context, id string) (domain.Session, error) {
	var r sessionRow
	err := s.db.NewSelect().Model(&r).Where("id = ? AND expires_at > ?", id, now()).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) TouchSession(ctx context.Context, tokenHash string, at time.Time, ip string) error {
	return affected(s.db.NewUpdate().Model((*sessionRow)(nil)).Set("last_used_at = ?, ip = ?", ts(at), ip).
		Where("token_hash = ?", tokenHash).Exec(ctx))
}

func (s *Store) ListSessions(ctx context.Context, userID string) ([]domain.Session, error) {
	var rows []sessionRow
	err := s.db.NewSelect().Model(&rows).Where("user_id = ? AND expires_at > ?", userID, now()).
		Order("last_used_at DESC", "id DESC").Scan(ctx)
	out := make([]domain.Session, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.revoke(ctx, true, "", func(db bun.IDB) *bun.DeleteQuery {
		return db.NewDelete().Model((*sessionRow)(nil)).Where("token_hash = ?", tokenHash)
	})
	return err
}

func (s *Store) ExpireSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("token_hash = ?", tokenHash).Exec(ctx)
	return mapErr(err)
}

func (s *Store) DeleteSessionByID(ctx context.Context, userID, id string) error {
	deleted, err := s.revoke(ctx, true, "", func(db bun.IDB) *bun.DeleteQuery {
		return db.NewDelete().Model((*sessionRow)(nil)).Where("user_id = ? AND id = ?", userID, id)
	})
	if err == nil && !deleted {
		return domain.ErrNotFound
	}
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID, keepTokenHash string) error {
	_, err := s.revoke(ctx, false, userID, func(db bun.IDB) *bun.DeleteQuery {
		return db.NewDelete().Model((*sessionRow)(nil)).Where("user_id = ? AND token_hash != ?", userID, keepTokenHash)
	})
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context) error {
	_, err := s.db.NewDelete().Model((*sessionRow)(nil)).Where("expires_at <= ?", now()).Exec(ctx)
	return mapErr(err)
}

func (s *Store) SetSessionConfirmed(ctx context.Context, tokenHash string, at time.Time) error {
	return affected(s.db.NewUpdate().Model((*sessionRow)(nil)).Set("confirmed_at = ?", ts(at)).
		Where("token_hash = ?", tokenHash).Exec(ctx))
}

func (s *Store) SetSessionMFA(ctx context.Context, tokenHash string, amr []string, at time.Time) error {
	return affected(s.db.NewUpdate().Model((*sessionRow)(nil)).Set("amr = ?, mfa_at = ?", strings.Join(amr, " "), ts(at)).
		Where("token_hash = ?", tokenHash).Exec(ctx))
}
