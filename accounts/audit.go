package accounts

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AuditKinds is every kind the module writes.
var AuditKinds = []AuditKind{AuditSetup, AuditSignIn, AuditSignInFailed, AuditPasswordChanged, AuditPasswordReset,
	AuditPasswordLink, AuditBanned, AuditUnbanned, AuditGroupAdded, AuditGroupRemoved, AuditAccountDeleted, AuditLocked,
	AuditPasswordCheckFailed, AuditRegistered, AuditInviteCreated, AuditInviteDeleted, AuditInviteAccepted,
	AuditSessionRevoked, AuditOtherSessionsRevoked, AuditSessionsRevoked, AuditTOTPEnabled, AuditTOTPDisabled, AuditRecoveryCodeUsed,
	AuditPasskeyAdded, AuditPasskeyRemoved, AuditMFAFailed, AuditStepUp, AuditPasskeyCloned, AuditSignInPending,
	AuditPasskeyRenamed, AuditInviteOpened, AuditUsernameChanged, AuditEmailChanged, AuditLeftKipitid, AuditPasskeyRecovered, AuditRecoveryLink,
	AuditSecondFactorsRemoved, AuditExternalLinked, AuditExternalUnlinked, AuditExternalRefused,
	AuditAgentConnected, AuditAgentDisconnected, AuditAgentTokenReused}

// AuditFilter narrows the audit log; a zero field matches every event.
type AuditFilter struct {
	Kinds []AuditKind
	// Email and Actor match whatever their case; Net is NetOf an IP, so an IPv6 /64 is one source.
	Email, Actor, Net string
	// From and To bound At, both included.
	From, To time.Time
	// Q is text in the email, actor, detail, IP or user agent.
	Q string
}

const (
	// AuditPage is how many events a page of the audit log holds.
	AuditPage = 100
	// DefaultAuditRetention is how long the audit log is kept (Options.AuditRetention): long enough to look into an old
	// incident, not for ever, as it holds people's addresses and devices. KeepAudit keeps it for ever.
	DefaultAuditRetention = 365 * 24 * time.Hour
	KeepAudit             = time.Duration(-1)
	pruneInterval         = 24 * time.Hour
	// maxAuditSearch caps the text the audit log is searched for, in characters as the app's field counts them.
	maxAuditSearch = 100
)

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
func (s *Service[U]) Audit(ctx context.Context, me U, q AuditQuery) ([]AuditEvent, error) {
	if !s.acct(&me).IsAdmin() {
		return nil, ErrNotAdmin
	}
	f, err := s.auditFilter(q)
	if err != nil {
		return nil, err
	}
	return s.repo.ListAudit(ctx, f, q.Before, AuditPage)
}

func (s *Service[U]) auditFilter(q AuditQuery) (AuditFilter, error) {
	f := AuditFilter{Email: strings.TrimSpace(q.Email), Actor: strings.TrimSpace(q.Actor), Q: strings.TrimSpace(q.Q)}
	if len(f.Email) > maxEmailBytes || len(f.Actor) > maxEmailBytes || utf8.RuneCountInString(f.Q) > maxAuditSearch {
		return f, ErrInvalidFilter
	}
	if q.Kinds != "" {
		for _, k := range strings.Split(q.Kinds, ",") {
			if !slices.Contains(s.auditKinds, AuditKind(k)) {
				return f, ErrInvalidFilter
			}
			f.Kinds = append(f.Kinds, AuditKind(k))
		}
		slices.Sort(f.Kinds)
		f.Kinds = slices.Compact(f.Kinds)
	}
	if q.IP != "" {
		if _, err := netip.ParseAddr(q.IP); err != nil {
			return f, ErrInvalidFilter
		}
		f.Net = NetOf(q.IP)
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

// Record writes a security event with the requesting client (ClientFrom). A failure is logged, never the caller's:
// the action already happened.
func (s *Service[U]) Record(ctx context.Context, e AuditEvent) {
	c := ClientFrom(ctx)
	e.At, e.IP, e.Net, e.UserAgent = s.now(), truncate(c.IP, 64), truncate(NetOf(c.IP), 64), truncate(c.UserAgent, maxUserAgentLength)
	// The log is kept: nothing in it grows with what a request sends.
	e.Email, e.Actor, e.Detail = truncate(e.Email, maxEmailBytes), truncate(e.Actor, maxEmailBytes), truncate(e.Detail, maxDetailBytes)
	if err := s.repo.Record(context.WithoutCancel(ctx), e); err != nil {
		s.log.Error("audit", "kind", e.Kind, "err", err)
	}
	s.pruneAudit(context.WithoutCancel(ctx))
}

// pruneAudit deletes the events older than Options.AuditRetention, at most once a day; the first event since the app
// started does too. The locks look back an hour at most, so they never miss one.
func (s *Service[U]) pruneAudit(ctx context.Context) {
	if s.opts.AuditRetention < 0 {
		return
	}
	now := s.now()
	s.pruneMu.Lock()
	due := now.Sub(s.pruned) >= pruneInterval
	if due {
		s.pruned = now
	}
	s.pruneMu.Unlock()
	if !due {
		return
	}
	if err := s.repo.PruneAudit(ctx, now.Add(-s.opts.AuditRetention)); err != nil {
		s.log.Error("prune the audit log", "err", err) // tomorrow, then
	}
}
