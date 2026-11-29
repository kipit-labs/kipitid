package auth

import (
	"context"
	"errors"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// IdentityView is a linked identity as its owner sees it: Provider is its provider's name, or the issuer once the
// provider is removed.
type IdentityView struct {
	domain.ExternalIdentity
	Provider string `json:"provider"`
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
	names := s.providerNames(ctx)
	out := Identities{Password: me.PasswordHash != "", Identities: make([]IdentityView, len(is))}
	for n, i := range is {
		out.Identities[n] = IdentityView{ExternalIdentity: i, Provider: names(i.Issuer)}
	}
	return out, nil
}

// providerNames names an issuer by its provider, or by itself once removed.
func (s *Service) providerNames(ctx context.Context) func(issuer string) string {
	ps, err := s.repos.ListProviders(ctx)
	if err != nil {
		s.log.Error("list providers", "err", err)
	}
	return func(issuer string) string {
		for _, p := range ps {
			if p.Issuer == issuer {
				return p.Name
			}
		}
		return issuer
	}
}

// Unlink removes one of the account's identities, as removing a passkey does: with the password when it has one, and
// its second factor lately when it has one. Never its last way to sign in.
func (s *Service) Unlink(ctx context.Context, me domain.User, sess domain.Session, id, password string) error {
	if err := s.changeFactors(ctx, me, sess, passwordOf(me, password)); err != nil {
		return err
	}
	i, err := s.repos.UnlinkIdentity(ctx, me.ID, id)
	if errors.Is(err, domain.ErrConflict) {
		return ErrLastSignIn
	}
	if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditExternalUnlinked, Email: me.Email, Detail: s.providerNames(ctx)(i.Issuer)})
	return nil
}
