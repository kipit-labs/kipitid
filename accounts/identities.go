package accounts

import (
	"context"
	"errors"
	"slices"
)

// IdentityView is a linked identity as its owner sees it: Provider is its provider's name, or the issuer once the
// provider is removed. ProviderID is the provider to confirm at: none once removed, or with sign-in off.
type IdentityView struct {
	ExternalIdentity
	Provider   string `json:"provider"`
	ProviderID string `json:"providerId,omitempty"`
}

// Identities are the ways the account signs in besides passkeys: a password or not, and its linked identities.
type Identities struct {
	Password   bool           `json:"password"`
	Identities []IdentityView `json:"identities"`
}

func (s *Service[U]) Identities(ctx context.Context, me U) (Identities, error) {
	a := s.acct(&me)
	is, err := s.repo.ListIdentities(ctx, a.ID)
	if err != nil {
		return Identities{}, err
	}
	of := s.providerOf(ctx)
	out := Identities{Password: a.PasswordHash != "" && !s.opts.PasswordsOff, Identities: make([]IdentityView, len(is))}
	for n, i := range is {
		p := of(i.Issuer)
		out.Identities[n] = IdentityView{ExternalIdentity: i, Provider: p.Name}
		if !p.SignInOff { // only a provider signing in can confirm
			out.Identities[n].ProviderID = p.ID
		}
	}
	return out, nil
}

// providerOf finds an issuer's provider: the home provider, an outside one, or once removed one named by the issuer,
// with no ID.
func (s *Service[U]) providerOf(ctx context.Context) func(issuer string) Provider {
	var ps []Provider
	if s.opts.Providers != nil {
		var err error
		if ps, err = s.opts.Providers.ListProviders(ctx); err != nil {
			s.log.Error("list providers", "err", err)
			ps = nil
		}
	}
	if s.opts.Home != nil {
		ps = append(ps, *s.opts.Home)
	}
	return func(issuer string) Provider {
		for _, p := range ps {
			if p.Issuer == issuer {
				return p
			}
		}
		return Provider{Name: issuer}
	}
}

// Unlink removes one of the account's identities, as removing a passkey does: with the password when it has one, and
// its second factor lately when it has one. Never its last way to sign in. The account's other sessions end, so
// whoever was in through the identity is out.
func (s *Service[U]) Unlink(ctx context.Context, me U, sess Session, id, password string) error {
	a := s.acct(&me)
	if s.opts.Home != nil {
		is, err := s.repo.ListIdentities(ctx, a.ID)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(is, func(i ExternalIdentity) bool { return i.ID == id && i.Issuer == s.opts.Home.Issuer }) {
			return ErrAtProvider // the home provider's identity is how the account signs in, for good
		}
	}
	if err := s.ChangeFactors(ctx, me, sess, &password); err != nil {
		return err
	}
	i, err := s.repo.UnlinkIdentity(ctx, a.ID, id)
	if errors.Is(err, ErrConflict) {
		return ErrLastSignIn
	}
	if err != nil {
		return err
	}
	if err := s.repo.DeleteUserSessions(ctx, a.ID, sess.TokenHash); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditExternalUnlinked, Email: a.Email, Detail: s.providerOf(ctx)(i.Issuer).Name})
	return nil
}

// signsInWith names the providers a signs in with when it has no password: a reset then gives it its first one,
// beside them. A failure only leaves them out.
func (s *Service[U]) signsInWith(ctx context.Context, a *Account) []string {
	if a.PasswordHash != "" {
		return nil
	}
	is, err := s.repo.ListIdentities(ctx, a.ID)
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
