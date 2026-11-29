package auth

import (
	"context"
	"errors"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ConfirmWindow is how long a confirmation by a provider lets an account without a password change how it signs in.
const ConfirmWindow = AdminMFAWindow

var (
	ErrConfirmRequired  = domain.Coded(domain.ErrForbidden, "confirm_required", "confirm it's you: sign in again at one of your providers")
	ErrExternalNotYours = domain.Coded(domain.ErrForbidden, "external_not_yours", "that account at the provider isn't the one linked to yours")
)

// StartConfirm has an account without a password confirm it's them: a fresh sign-in at one of its own identities,
// recorded on sess, stands in for the password for ConfirmWindow.
func (s *Service) StartConfirm(ctx context.Context, me domain.User, sess domain.Session, providerID string) (ExternalStart, error) {
	return s.startExternal(ctx, externalFlow{purpose: extConfirm, providerID: providerID, page: "/", userID: me.ID,
		sessionHash: sess.TokenHash, flow: domain.ExternalFlow{Fresh: true}})
}

// confirm records the confirmation of the account that started f, if the identity is its own.
func (s *Service) confirm(ctx context.Context, p domain.ExternalProvider, f externalFlow, c domain.ExternalClaims) (domain.User, error) {
	u, err := s.flowUser(ctx, f)
	if err != nil {
		return domain.User{}, err
	}
	i, err := s.repos.GetIdentity(ctx, p.Issuer, c.Subject)
	if errors.Is(err, domain.ErrNotFound) || err == nil && i.UserID != u.ID {
		return domain.User{}, ErrExternalNotYours
	}
	if err != nil {
		return domain.User{}, err
	}
	if err := s.repos.SetSessionConfirmed(ctx, f.sessionHash, s.now()); err != nil {
		return domain.User{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditStepUp, Email: u.Email, Detail: amrExternal + " " + p.Name})
	return u, nil
}
