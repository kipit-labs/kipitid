package accounts

import (
	"context"
	"errors"
	"slices"
)

// Passes: another app of the world asking this one for something as a person signed in there (the client module's full
// passes). One stands in for a session for a single request, and is never one: nothing is stored of it.

// AuthenticatePass is the account of whom a full pass is for, as Authenticate is a session's: id is what the pass says
// (the client module's VerifyFullPass), with AuthTime when it was signed. Only for an app connected to kipitid
// (Options.Kipitid). The first one joins the person the sync made, by SignInHome's rules: an account made here with their
// email is ErrLinkRequired, theirs to hand over by signing in here. A second factor of the account's own, which no pass
// proves, is ErrPassSecondFactor. They are never admin with a pass, and the session it returns holds nowhere else: no ID,
// no sign-in time, no second factor. Refusals aren't audited, unlike a sign-in's: every request of a page would be.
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
	if s.opts.Home == nil || s.opts.Kipitid == nil {
		return none, ErrSignedOut
	}
	p := s.home()
	if id.Subject == "" || id.Issuer != "" && id.Issuer != p.Issuer {
		return none, s.noSubject(p)
	}
	if err := s.notLeft(ctx); err != nil {
		return none, err
	}
	i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject)
	if errors.Is(err, ErrNotFound) {
		// Not synced yet, or deleted at kipitid since the pass was signed: only the sync makes people, or it would be again.
		return none, ErrProviderUnavailable
	}
	if err != nil {
		return none, err
	}
	u, err := s.repo.GetUser(ctx, i.UserID)
	if err != nil {
		return none, err
	}
	if a := s.acct(&u); a.BannedAt != nil {
		return none, Banned(a.BanReason)
	}
	if err := s.homeRefuses(u, id); err != nil {
		return none, err
	}
	if s.acct(&u).MFA {
		return none, ErrPassSecondFactor
	}
	if u, err = s.passEmail(ctx, p, u, i, id); err != nil {
		return none, err
	}
	return u, s.settle(ctx, u)
}

// passEmail gives u the email of a pass: their first one, or another than last time in a pass signed since (an older one,
// still good, would put the old email back). Otherwise nothing is written.
func (s *Service[U]) passEmail(ctx context.Context, p Provider, u U, i ExternalIdentity, id Identity) (U, error) {
	first := s.acct(&u).Email == ""
	var err error
	switch {
	case first:
		u, err = s.join(ctx, p, u, id)
	case id.Email != i.Email && (i.LastUsedAt == nil || id.AuthTime.After(*i.LastUsedAt)):
		u, err = s.followHomeEmail(ctx, u, id)
	default:
		return u, nil
	}
	if err != nil {
		return u, err
	}
	if err := s.repo.IdentityUsed(ctx, i.ID, id.Email, s.now()); err != nil {
		s.log.Warn("identity used", "err", err)
	}
	return u, s.notLeft(ctx) // a leave alongside
}
