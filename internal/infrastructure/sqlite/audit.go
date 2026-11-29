package sqlite

import (
	"context"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// shortcut: events are kept forever; prune old ones (keeping the lockout window) if the table grows too big.
func (s *Store) Record(ctx context.Context, e domain.AuditEvent) error {
	row := auditRow{ID: ids.New(), At: ts(e.At), Kind: e.Kind, Email: e.Email, Actor: e.Actor, IP: e.IP, Net: e.Net,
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

func (s *Store) Failures(ctx context.Context, kind domain.AuditKind, email, net string, since time.Time) (int, error) {
	resets := []domain.AuditKind{domain.AuditSignIn, domain.AuditPasswordReset, domain.AuditPasswordChanged}
	if kind == domain.AuditMFAFailed {
		resets = resets[:1]
	}
	q := s.db.NewSelect().Model((*auditRow)(nil)).
		Where("email = ? AND kind = ? AND at > ?", email, kind, ts(since)).
		Where("at > COALESCE((SELECT max(at) FROM audit_events WHERE email = ? AND kind IN (?)), '')", email, bun.List(resets))
	if net != "" {
		q = q.Where("net = ?", net)
	}
	n, err := q.Count(ctx)
	return n, mapErr(err)
}
