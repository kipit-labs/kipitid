package auth

import (
	"context"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrRecoveryNeedsEmail is a recovery link asked of a server sending no email: the admin never holds one.
var ErrRecoveryNeedsEmail = domain.Coded(domain.ErrInvalid, "recovery_needs_email", "this server sends no email: run kipitid recovery-link <email> on the server")

// RecoveryLink emails user id a recovery link, for whoever lost every second factor: opening it removes them, then
// adds a passkey or sets a new password. It goes to the account's address alone, never to the admin, so an admin
// may send one to another admin; without email, `kipitid recovery-link` on the server prints one.
func (s *Service) RecoveryLink(ctx context.Context, me domain.User, id string) error {
	u, err := s.other(ctx, me, id)
	if err != nil {
		return err
	}
	if u.BannedAt != nil {
		return ErrBannedUser
	}
	if s.mailer == nil {
		return ErrRecoveryNeedsEmail
	}
	link, err := s.issueReset(ctx, u.ID, AdminResetTTL, true)
	if err != nil {
		return err
	}
	subject, body := emailsIn(u.Language).recoveryLink.render(s.brandName(ctx), link)
	if err := s.mailer.Send(ctx, u.Email, subject, body); err != nil {
		_ = s.repos.DeleteResets(context.WithoutCancel(ctx), u.ID)
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRecoveryLink, Email: u.Email, Actor: me.Email})
	return nil
}

// CommandRecoveryLink is a recovery link for the account of email, printed on the server: without email, or for the
// last admin. Whoever has a shell there owns the database anyway.
func (s *Service) CommandRecoveryLink(ctx context.Context, email string) (string, error) {
	email, err := normalizeEmail(email)
	if err != nil {
		return "", err
	}
	u, err := s.repos.GetUserByEmail(ctx, email)
	if err != nil {
		return "", err
	}
	if u.BannedAt != nil {
		return "", ErrBannedUser
	}
	link, err := s.issueReset(ctx, u.ID, AdminResetTTL, true)
	if err != nil {
		return "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRecoveryLink, Email: u.Email, Detail: "kipitid recovery-link"})
	return link, nil
}

// removeSecondFactors removes u's passkeys, authenticator app and recovery codes, as a recovery link does when used.
func (s *Service) removeSecondFactors(ctx context.Context, u domain.User) error {
	if err := s.repos.RemoveSecondFactors(ctx, u.ID); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSecondFactorsRemoved, Email: u.Email})
	return nil
}
