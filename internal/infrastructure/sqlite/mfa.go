package sqlite

import (
	"context"
	"errors"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// shortcut: TOTP secrets are stored in the clear, as the database's backups hold them; encrypt them with a key in the
// data directory (as device.key) if backups go where the data directory doesn't.
func (s *Store) SetTOTP(ctx context.Context, userID, secret string, recoveryHashes []string) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := affected(tx.NewUpdate().Model((*userRow)(nil)).Set("totp_secret = ?, totp_step = 0", secret).
			Where("id = ?", userID).Exec(ctx)); err != nil {
			return err
		}
		if _, err := tx.NewDelete().Model((*recoveryRow)(nil)).Where("user_id = ?", userID).Exec(ctx); err != nil {
			return mapErr(err)
		}
		if len(recoveryHashes) == 0 {
			return nil
		}
		rows := make([]recoveryRow, len(recoveryHashes))
		for i, h := range recoveryHashes {
			rows[i] = recoveryRow{UserID: userID, CodeHash: h}
		}
		_, err := tx.NewInsert().Model(&rows).Exec(ctx)
		return mapErr(err)
	})
}

// UseTOTPStep moves the user's last step forward only: two requests with one code can't both pass.
func (s *Store) UseTOTPStep(ctx context.Context, userID string, step int64) error {
	err := affected(s.db.NewUpdate().Model((*userRow)(nil)).Set("totp_step = ?", step).
		Where("id = ? AND totp_step < ?", userID, step).Exec(ctx))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrConflict
	}
	return err
}

func (s *Store) UseRecoveryCode(ctx context.Context, userID, hash string) error {
	return affected(s.db.NewDelete().Model((*recoveryRow)(nil)).Where("user_id = ? AND code_hash = ?", userID, hash).Exec(ctx))
}

func (s *Store) CountRecoveryCodes(ctx context.Context, userID string) (int, error) {
	n, err := s.db.NewSelect().Model((*recoveryRow)(nil)).Where("user_id = ?", userID).Count(ctx)
	return n, mapErr(err)
}

func (s *Store) CreatePasskey(ctx context.Context, p domain.Passkey) (domain.Passkey, error) {
	row := passkeyRow{ID: ids.New(), UserID: p.UserID, Name: p.Name, CredentialID: p.CredentialID,
		Credential: string(p.Credential), Synced: p.Synced, CreatedAt: now()}
	if _, err := s.db.NewInsert().Model(&row).Exec(ctx); err != nil {
		return domain.Passkey{}, mapErr(err)
	}
	return row.domain(), nil
}

func (s *Store) ListPasskeys(ctx context.Context, userID string) ([]domain.Passkey, error) {
	var rows []passkeyRow
	err := s.db.NewSelect().Model(&rows).Where("user_id = ?", userID).Order("id").Scan(ctx)
	out := make([]domain.Passkey, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) GetPasskeyByCredentialID(ctx context.Context, credentialID string) (domain.Passkey, error) {
	var r passkeyRow
	err := s.db.NewSelect().Model(&r).Where("credential_id = ?", credentialID).Scan(ctx)
	return r.domain(), mapErr(err)
}

func (s *Store) RenamePasskey(ctx context.Context, userID, id, name string) error {
	return affected(s.db.NewUpdate().Model((*passkeyRow)(nil)).Set("name = ?", name).
		Where("user_id = ? AND id = ?", userID, id).Exec(ctx))
}

func (s *Store) DeletePasskey(ctx context.Context, userID, id string) (domain.Passkey, error) {
	var r passkeyRow
	res, err := s.db.NewDelete().Model(&r).Where("user_id = ? AND id = ?", userID, id).Returning("*").Exec(ctx)
	return r.domain(), affected(res, err)
}

func (s *Store) PasskeyUsed(ctx context.Context, id string, credential []byte, at time.Time) error {
	return affected(s.db.NewUpdate().Model((*passkeyRow)(nil)).Set("credential = ?, last_used_at = ?", string(credential), ts(at)).
		Where("id = ?", id).Exec(ctx))
}
