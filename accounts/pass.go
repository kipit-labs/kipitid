package accounts

import (
	"context"
	"errors"
	"slices"
)

// Passes: another app of the world asking this one for something as a person signed in there (the client module's full
// passes). One stands in for a session for a single request, and is never one: nothing is stored of it.

// AuthenticatePass is the account of whom a full pass is for, as Authenticate is a session's: id is what the pass says
// (the client module's VerifyFullPass), with AuthTime when it was signed. The first one makes the person's account, by
// SignInHome's rules: an account made here with their email is ErrLinkRequired, theirs to hand over by signing in here. A
// second factor of the account's own, which no pass proves, is ErrPassSecondFactor. They are never admin with a pass, and
// the session it returns holds nowhere else: no ID, no sign-in time, no second factor.
func (s *Service[U]) AuthenticatePass(ctx context.Context, id Identity) (U, Session, error) {
	var none U
	u, err := s.passAccount(ctx, id)
	if err != nil {
		return none, Session{}, err
	}
	a := s.acct(&u)
	a.Groups = slices.DeleteFunc(slices.Clone(a.Groups), func(g string) bool { return g == GroupAdmin })
	return u, Session{UserID: a.ID, AMR: []string{amrExternal}, SID: id.SID}, nil
}

func (s *Service[U]) passAccount(ctx context.Context, id Identity) (U, error) {
	var none U
	if err := needClient(ctx); err != nil {
		return none, err
	}
	if s.opts.Home == nil {
		return none, ErrSignedOut
	}
	p := s.home()
	u, err := s.passKnown(ctx, p, id)
	if errors.Is(err, ErrNotFound) { // their first time here, or another email since: what a sign-in does then
		// A refusal isn't audited, unlike a sign-in's: every request of the page they are on would be.
		u, err = s.accountOf(ctx, p, id)
	}
	if err != nil {
		return none, err
	}
	if s.acct(&u).MFA {
		return none, ErrPassSecondFactor
	}
	return u, s.settle(ctx, u)
}

// passKnown is the account of id as it is here, with nothing to write: ErrNotFound when a sign-in would change it.
func (s *Service[U]) passKnown(ctx context.Context, p Provider, id Identity) (U, error) {
	var none U
	if id.Issuer != "" && id.Issuer != p.Issuer {
		return none, s.noSubject(p)
	}
	if err := s.notLeft(ctx); err != nil {
		return none, err
	}
	i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject)
	if err != nil {
		return none, err
	}
	u, err := s.repo.GetUser(ctx, i.UserID)
	if err != nil {
		return none, err
	}
	a := s.acct(&u)
	if a.BannedAt != nil {
		return none, Banned(a.BanReason)
	}
	if err := s.homeRefuses(u, id); err != nil {
		return none, err
	}
	if email, err := NormalizeEmail(id.Email); a.Email == "" || err == nil && email != i.Email && email != a.Email {
		return none, ErrNotFound
	}
	return u, nil
}
