package auth

import (
	"context"
	"errors"
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// IdentityView is a linked identity as its owner sees it: Provider is its provider's name, or the issuer once the
// provider is removed. ProviderID is the provider to confirm at: none once removed, or with sign-in off.
type IdentityView struct {
	domain.ExternalIdentity
	Provider   string `json:"provider"`
	ProviderID string `json:"providerId,omitempty"`
}

// Identities are the ways the account signs in besides passkeys: a password or not, and its linked identities.
type Identities struct {
	Password   bool           `json:"password"`
	Identities []IdentityView `json:"identities"`
}

func (s *Service) Identities(ctx context.Context, me domain.User) (Identities, error) {
	is, err := s.repos.ListIdentities(ctx, me.ID)
	if err != nil {
		return Identities{}, err
	}
	of := s.providerOf(ctx)
	out := Identities{Password: me.PasswordHash != "" && !s.opts.PasswordsOff, Identities: make([]IdentityView, len(is))}
	for n, i := range is {
		p := of(i.Issuer)
		out.Identities[n] = IdentityView{ExternalIdentity: i, Provider: p.Name}
		if !p.SignInOff { // only a provider signing in can confirm
			out.Identities[n].ProviderID = p.ID
		}
	}
	return out, nil
}

// providerOf finds an issuer's provider; once removed, one named by the issuer, with no ID.
func (s *Service) providerOf(ctx context.Context) func(issuer string) domain.ExternalProvider {
	ps, err := s.repos.ListProviders(ctx)
	if err != nil {
		s.log.Error("list providers", "err", err)
		ps = nil
	}
	return func(issuer string) domain.ExternalProvider {
		for _, p := range ps {
			if p.Issuer == issuer {
				return p
			}
		}
		return domain.ExternalProvider{Name: issuer}
	}
}

// Unlink removes one of the account's identities, as removing a passkey does: with the password when it has one, and
// its second factor lately when it has one. Never its last way to sign in. The account's other sessions end, so
// whoever was in through the identity is out.
func (s *Service) Unlink(ctx context.Context, me domain.User, sess domain.Session, id, password string) error {
	if err := s.changeFactors(ctx, me, sess, &password); err != nil {
		return err
	}
	i, err := s.repos.UnlinkIdentity(ctx, me.ID, id)
	if errors.Is(err, domain.ErrConflict) {
		return ErrLastSignIn
	}
	if err != nil {
		return err
	}
	if err := s.repos.DeleteUserSessions(ctx, me.ID, sess.TokenHash); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditExternalUnlinked, Email: me.Email, Detail: s.providerOf(ctx)(i.Issuer).Name})
	return nil
}

// passwordlessVia names the providers u signs in with, when it has no password: a reset then gives it its first one,
// beside them. A failure only leaves them out.
func (s *Service) passwordlessVia(ctx context.Context, u domain.User) []string {
	if u.PasswordHash != "" {
		return nil
	}
	is, err := s.repos.ListIdentities(ctx, u.ID)
	if err != nil {
		s.log.Error("list identities", "err", err)
		return nil
	}
	of := s.providerOf(ctx)
	var out []string
	for _, i := range is {
		if p := of(i.Issuer); p.ID != "" && !slices.Contains(out, p.Name) {
			out = append(out, p.Name)
		}
	}
	return out
}
