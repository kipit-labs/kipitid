package auth

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const (
	// AuditPage is how many events a page of the audit log holds.
	AuditPage = 100
	// maxAuditSearch caps the text the audit log is searched for, in characters as the app's field counts them.
	maxAuditSearch = 100
)

var ErrInvalidFilter = domain.Coded(domain.ErrInvalid, "invalid_filter", "this filter is not valid")

// AuditQuery is what an admin asks of the audit log, as sent: each field empty for any.
type AuditQuery struct {
	// Kinds is a comma-separated list of AuditKind.
	Kinds, Email, Actor, IP string
	// From and To are RFC 3339 times.
	From, To string
	Q        string
	// Before is an event ID: the page goes on from there.
	Before string
}

// Audit is a page of the security events q matches, newest first.
func (s *Service) Audit(ctx context.Context, me domain.User, q AuditQuery) ([]domain.AuditEvent, error) {
	if !me.IsAdmin() {
		return nil, ErrNotAdmin
	}
	f, err := auditFilter(q)
	if err != nil {
		return nil, err
	}
	return s.repos.ListAudit(ctx, f, q.Before, AuditPage)
}

func auditFilter(q AuditQuery) (domain.AuditFilter, error) {
	f := domain.AuditFilter{Email: strings.TrimSpace(q.Email), Actor: strings.TrimSpace(q.Actor), Q: strings.TrimSpace(q.Q)}
	if len(f.Email) > maxEmailBytes || len(f.Actor) > maxEmailBytes || utf8.RuneCountInString(f.Q) > maxAuditSearch {
		return f, ErrInvalidFilter
	}
	if q.Kinds != "" {
		for k := range strings.SplitSeq(q.Kinds, ",") {
			if !slices.Contains(domain.AuditKinds, domain.AuditKind(k)) {
				return f, ErrInvalidFilter
			}
			f.Kinds = append(f.Kinds, domain.AuditKind(k))
		}
		slices.Sort(f.Kinds)
		f.Kinds = slices.Compact(f.Kinds)
	}
	if q.IP != "" {
		if _, err := netip.ParseAddr(q.IP); err != nil {
			return f, ErrInvalidFilter
		}
		f.Net = domain.NetOf(q.IP)
	}
	var err error
	if f.From, err = rfc3339(q.From); err != nil {
		return f, err
	}
	if f.To, err = rfc3339(q.To); err != nil {
		return f, err
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.From.After(f.To) {
		return f, ErrInvalidFilter
	}
	return f, nil
}

// rfc3339 parses s in UTC; "" is the zero time.
func rfc3339(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return t, ErrInvalidFilter
	}
	return t.UTC(), nil
}
