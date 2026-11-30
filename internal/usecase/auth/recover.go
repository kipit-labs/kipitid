package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrRecoveryNeedsAdmin is a reset link to an account whose second factor can't be passed without its passkeys: no
// authenticator app on this server, no recovery code left.
var ErrRecoveryNeedsAdmin = domain.Coded(domain.ErrForbidden, "recovery_needs_admin", "your second factor can't be passed without your passkey: ask your admin")

const purposeRecover = "recover"

// RecoveryStart starts adding a passkey with a reset link; Code is whether the account's second factor must pass too
// (a code from the authenticator app or a recovery code).
type RecoveryStart struct {
	Ceremony
	Code bool `json:"code"`
}

// RecoverOptions starts adding a passkey with a reset link (token), for whoever lost theirs. The link is the first
// step only, as for a new password: an account with a second factor gives a code too.
func (s *Service) RecoverOptions(ctx context.Context, token string) (RecoveryStart, error) {
	if s.opts.Passkeys == nil {
		return RecoveryStart{}, ErrPasskeysOff
	}
	u, err := s.resetUser(ctx, token)
	if err != nil {
		return RecoveryStart{}, err
	}
	if u.MFA {
		methods := s.methods(ctx, u)
		if !slices.Contains(methods, "totp") && !slices.Contains(methods, "recovery") {
			return RecoveryStart{}, ErrRecoveryNeedsAdmin
		}
	}
	existing, err := s.repos.ListPasskeys(ctx, u.ID)
	if err != nil {
		return RecoveryStart{}, err
	}
	options, state, err := s.opts.Passkeys.BeginRegistration(u, existing)
	c, err := s.begin(purposeRecover, u.ID, options, state, err)
	return RecoveryStart{Ceremony: c, Code: u.MFA}, err
}

// RecoverWithPasskey consumes a reset link (token) by adding the passkey the browser made for the ceremony, once the
// account's second factor passed with code when it has one. Every other session is signed out, pending links and
// sign-ins die, and the user is signed in with the new passkey.
func (s *Service) RecoverWithPasskey(ctx context.Context, token, code, ceremonyID, name string, response []byte) (domain.User, string, NewPasskey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return domain.User{}, "", NewPasskey{}, ErrPasskeyName
	}
	u, err := s.resetUser(ctx, token)
	if err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purposeRecover || c.userID != u.ID || s.opts.Passkeys == nil {
		return domain.User{}, "", NewPasskey{}, ErrPasskeyRefused
	}
	existing, err := s.repos.ListPasskeys(ctx, u.ID)
	if err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	p, err := s.opts.Passkeys.FinishRegistration(u, existing, c.state, response)
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return domain.User{}, "", NewPasskey{}, ErrPasskeyRefused
	}
	if u.MFA {
		if _, err := s.verify(ctx, u, Proof{Code: code}); err != nil {
			return domain.User{}, "", NewPasskey{}, err
		}
	}
	if _, err := s.repos.ConsumeReset(ctx, hashToken(token)); errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", NewPasskey{}, ErrInvalidReset
	} else if err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	p.Name = name
	if p, err = s.repos.CreatePasskey(ctx, p); errors.Is(err, domain.ErrConflict) {
		return domain.User{}, "", NewPasskey{}, ErrPasskeyExists
	} else if err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	added := NewPasskey{Passkey: p}
	codes, hashes := newRecoveryCodes()
	if ok, err := s.repos.AddRecoveryCodes(ctx, u.ID, hashes); err != nil {
		return domain.User{}, "", NewPasskey{}, err
	} else if ok {
		added.RecoveryCodes = codes
	}
	if err := s.repos.DeleteUserSessions(ctx, u.ID, ""); err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	s.dropPending(u.ID)
	if err := s.repos.DeleteResets(ctx, u.ID); err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyRecovered, Email: u.Email, Detail: name})
	amr := []string{p.AMR(), amrMFA}
	session, err := s.newSessionWith(ctx, u.ID, amr)
	if err != nil {
		return domain.User{}, "", NewPasskey{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: u.Email, Detail: strings.Join(amr, " ")})
	return u, session, added, nil
}

// resetUser is the account of an unexpired reset link (token), not banned. The link stays for ConsumeReset.
func (s *Service) resetUser(ctx context.Context, token string) (domain.User, error) {
	r, err := s.repos.FindReset(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, ErrInvalidReset
	} else if err != nil {
		return domain.User{}, err
	}
	u, err := s.repos.GetUser(ctx, r.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, ErrInvalidReset
	} else if err != nil {
		return domain.User{}, err
	}
	if u.BannedAt != nil {
		return domain.User{}, banned(u.BanReason)
	}
	return u, nil
}
