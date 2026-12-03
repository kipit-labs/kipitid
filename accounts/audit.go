package accounts

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AuditKind names a security event. The app adds its own kinds (Options.AuditKinds).
type AuditKind string

const (
	AuditSetup           AuditKind = "setup"
	AuditSignIn          AuditKind = "sign_in"
	AuditSignInFailed    AuditKind = "sign_in_failed"
	AuditPasswordChanged AuditKind = "password_changed"
	AuditPasswordReset   AuditKind = "password_reset"
	AuditPasswordLink    AuditKind = "password_link"
	AuditBanned          AuditKind = "banned"
	AuditUnbanned        AuditKind = "unbanned"
	AuditGroupAdded      AuditKind = "group_added"
	AuditGroupRemoved    AuditKind = "group_removed"
	AuditAccountDeleted  AuditKind = "account_deleted"
	// AuditLocked is a sign-in or password check refused by a lock, the right password or not.
	AuditLocked AuditKind = "locked"
	// AuditPasswordCheckFailed is a wrong current password, to change the password or delete the account.
	AuditPasswordCheckFailed  AuditKind = "password_check_failed"
	AuditRegistered           AuditKind = "registered"
	AuditInviteCreated        AuditKind = "invite_created"
	AuditInviteDeleted        AuditKind = "invite_deleted"
	AuditInviteAccepted       AuditKind = "invite_accepted"
	AuditSessionRevoked       AuditKind = "session_revoked"
	AuditOtherSessionsRevoked AuditKind = "other_sessions_revoked"
	AuditTOTPEnabled          AuditKind = "totp_enabled"
	AuditTOTPDisabled         AuditKind = "totp_disabled"
	AuditRecoveryCodeUsed     AuditKind = "recovery_code_used"
	AuditPasskeyAdded         AuditKind = "passkey_added"
	AuditPasskeyRemoved       AuditKind = "passkey_removed"
	// AuditMFAFailed is a wrong code or a refused passkey as a second factor: at sign-in, step-up or to turn TOTP off.
	AuditMFAFailed AuditKind = "mfa_failed"
	// AuditStepUp is a second factor passed again by a signed-in session, as admin actions need one within minutes.
	AuditStepUp AuditKind = "step_up"
	// AuditPasskeyCloned is a passkey whose signature counter didn't move forward: two devices hold it. Refused.
	AuditPasskeyCloned AuditKind = "passkey_cloned"
	// AuditSignInPending is a first factor passed, waiting for the second: detail "reset" for a reset link, or the
	// first factor's amr when it isn't the password.
	AuditSignInPending  AuditKind = "sign_in_pending"
	AuditPasskeyRenamed AuditKind = "passkey_renamed" // detail: the new name
	// AuditInviteOpened is an invite link opened: its page asked which email the invite is for.
	AuditInviteOpened AuditKind = "invite_opened"
	// The account took a username; detail: the old one → the new one.
	AuditUsernameChanged AuditKind = "username_changed"
	// AuditPasskeyRecovered is a passkey added with a reset link, by whoever lost theirs; detail: its name.
	AuditPasskeyRecovered AuditKind = "passkey_recovered"
	// AuditRecoveryLink is a recovery link sent by an admin (Actor) or printed on the server (detail: the command);
	// AuditSecondFactorsRemoved is one used: the account's passkeys, authenticator app and recovery codes are gone.
	AuditRecoveryLink         AuditKind = "recovery_link"
	AuditSecondFactorsRemoved AuditKind = "second_factors_removed"
)

// AuditKinds is every kind the module writes.
var AuditKinds = []AuditKind{AuditSetup, AuditSignIn, AuditSignInFailed, AuditPasswordChanged, AuditPasswordReset,
	AuditPasswordLink, AuditBanned, AuditUnbanned, AuditGroupAdded, AuditGroupRemoved, AuditAccountDeleted, AuditLocked,
	AuditPasswordCheckFailed, AuditRegistered, AuditInviteCreated, AuditInviteDeleted, AuditInviteAccepted,
	AuditSessionRevoked, AuditOtherSessionsRevoked, AuditTOTPEnabled, AuditTOTPDisabled, AuditRecoveryCodeUsed,
	AuditPasskeyAdded, AuditPasskeyRemoved, AuditMFAFailed, AuditStepUp, AuditPasskeyCloned, AuditSignInPending,
	AuditPasskeyRenamed, AuditInviteOpened, AuditUsernameChanged, AuditPasskeyRecovered, AuditRecoveryLink,
	AuditSecondFactorsRemoved, AuditExternalLinked, AuditExternalUnlinked, AuditExternalRefused}

// AuditEvent is one security event. Emails are copied in, so the log outlives the accounts.
type AuditEvent struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	Kind AuditKind `json:"kind"`
	// Email is whose account it is about (as typed, for a failed sign-in); Actor the admin's who did it, if not them.
	Email string `json:"email"`
	Actor string `json:"actor,omitempty"`
	IP    string `json:"ip"`
	// Net is NetOf(IP), what the sign-in lock counts by.
	Net       string `json:"-"`
	UserAgent string `json:"userAgent"`
	// Detail is the ban reason, the group, a passkey's name, or how a sign-in went (its amr values).
	Detail string `json:"detail,omitempty"`
}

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
}
