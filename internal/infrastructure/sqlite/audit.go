package sqlite

import (
	"context"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// shortcut: events are kept forever; prune old ones (keeping the lockout window) if the table grows too big.
func (s *Store) Record(ctx context.Context, e domain.AuditEvent) error {
	row := auditRow{ID: ids.New(), At: ts(e.At), Kind: e.Kind, Email: e.Email, Actor: e.Actor, IP: e.IP,
		UserAgent: e.UserAgent, Detail: e.Detail}
	_, err := s.db.NewInsert().Model(&row).Exec(ctx)
	return mapErr(err)
}

func (s *Store) ListAudit(ctx context.Context, before string, limit int) ([]domain.AuditEvent, error) {
	var rows []auditRow
	q := s.db.NewSelect().Model(&rows).Order("id DESC").Limit(limit)
	if before != "" {
		q = q.Where("id < ?", before)
	}
	err := q.Scan(ctx)
	out := make([]domain.AuditEvent, len(rows))
	for i, r := range rows {
		out[i] = r.domain()
	}
	return out, mapErr(err)
}

func (s *Store) FailedSignIns(ctx context.Context, email string, since time.Time) (int, error) {
	n, err := s.db.NewSelect().Model((*auditRow)(nil)).
		Where("email = ? AND kind = ? AND at > ?", email, domain.AuditSignInFailed, ts(since)).
		Where("at > COALESCE((SELECT max(at) FROM audit_events WHERE email = ? AND kind IN (?, ?, ?)), '')",
			email, domain.AuditSignIn, domain.AuditPasswordReset, domain.AuditPasswordChanged).
		Count(ctx)
	return n, mapErr(err)
}
