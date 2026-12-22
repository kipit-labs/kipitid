package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// Leaving kipitid: the app keeps its people, each getting a way in of its own, and knows them again should it come back.

const leftPrefix = "left:"

// LeftIssuer is the issuer an account's identity at issuer is kept under once the app left it (Kipitid.Leave): it signs
// no one in, and says who the account was if the app comes back.
func LeftIssuer(issuer string) string { return leftPrefix + issuer }

// IsLeftIssuer is whether an identity's issuer is one LeftIssuer made: an app's own queries leave such identities out,
// as they are no way in and no tie to kipitid.
func IsLeftIssuer(issuer string) bool { return strings.HasPrefix(issuer, leftPrefix) }

// ErrNotOnKipitid is Kipitid.Leave with an issuer the app has no one of: not connected, or at another address.
var ErrNotOnKipitid = errors.New("accounts: no one here is from this kipitid: check the address the app is set up with")

// ErrLeftKipitid is what the app's sync returns, writing nothing, between Kipitid.Leave and Kipitid.Rejoin: a server
// still running would bring everyone back as new people.
var ErrLeftKipitid = errors.New("accounts: the app left kipitid: start it without kipitid, or restart it to connect again")

// LeaveKipitid takes the app off its home provider, kipitid, and keeps its people: for a command in the app's
// container, as it needs nothing of kipitid's, which may be gone. Everyone keeps their account and data, signed out;
// the account of email, someone who signed in here before, is the app's admin from now on, and link lets them choose a
// password once the app runs without kipitid. They hand the others theirs (PasswordLink). Kipitid's other admins are
// members, its bans are the app's. Run again, it gives a new link; once
// the app runs without kipitid, CommandRecoveryLink does.
func (s *Service[U]) LeaveKipitid(ctx context.Context, email string) (link string, err error) {
	if s.opts.Home == nil || s.opts.Kipitid == nil {
		return "", errors.New("accounts: LeaveKipitid needs Options.Home and Options.Kipitid")
	}
	if email, err = NormalizeEmail(email); err != nil {
		return "", err
	}
	u, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		return "", err
	}
	a := s.acct(&u)
	home, err := s.homeLinked(ctx, a.ID)
	if err != nil {
		return "", err
	}
	if err := s.opts.Kipitid.Leave(ctx, s.opts.Home.Issuer, a.ID); errors.Is(err, ErrConflict) {
		return "", ErrBannedUser
	} else if err != nil {
		return "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditLeftKipitid, Email: a.Email, Detail: s.opts.Home.Name})
	// Kipitid held the second factor of an account it signed in; one of the app's own keeps its.
	if link, err = s.issueReset(ctx, a, AdminResetTTL, home); err != nil {
		return "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRecoveryLink, Email: a.Email})
	return link, nil
}

// rejoin connects an app that left kipitid to it again, before its first sync.
func (s *Service[U]) rejoin(ctx context.Context) error {
	if s.opts.Home == nil || s.opts.Kipitid == nil {
		return nil
	}
	left, err := s.opts.Kipitid.Left(ctx)
	if err != nil || !left {
		return err
	}
	if err := s.opts.Kipitid.Rejoin(ctx, s.opts.Home.Issuer); err != nil {
		return err
	}
	s.log.Info("connected to kipitid again: who has no password or passkey here signs in there, the others link their account")
	return nil
}

// notLeft refuses the home provider's sign-ins on a server still running since the app left it.
func (s *Service[U]) notLeft(ctx context.Context) error {
	if s.opts.Kipitid == nil {
		return nil
	}
	left, err := s.opts.Kipitid.Left(ctx)
	if err == nil && left {
		err = ErrProviderUnavailable
	}
	return err
}

// madeHere is the account the home provider's id may link: who the subject was before the app left the provider, else
// the one with email. ErrNotFound when there is none.
func (s *Service[U]) madeHere(ctx context.Context, id Identity, email string) (U, error) {
	i, err := s.repo.GetIdentity(ctx, LeftIssuer(s.opts.Home.Issuer), id.Subject)
	if err == nil {
		linked, err := s.homeLinked(ctx, i.UserID)
		if err != nil {
			return *new(U), err
		}
		if u, err := s.repo.GetUser(ctx, i.UserID); err != nil || s.acct(&u).Email != "" && !linked {
			return u, err
		}
	} else if !errors.Is(err, ErrNotFound) {
		return *new(U), err
	}
	return s.repo.GetUserByEmail(ctx, email)
}

// noWayIn is whether a has no way in yet but a link from an admin: no password, no passkey and no provider the app
// has (one it left, or removed, signs no one in).
func (s *Service[U]) noWayIn(ctx context.Context, a *Account) (bool, error) {
	if a.AtProvider || a.PasswordHash != "" || a.MFA {
		return false, nil
	}
	is, err := s.repo.ListIdentities(ctx, a.ID)
	if err != nil || len(is) == 0 {
		return err == nil, err
	}
	of := s.providerOf(ctx)
	return !slices.ContainsFunc(is, func(i ExternalIdentity) bool { return of(i.Issuer).ID != "" }), nil
}

// giveEmail gives u, someone kipitid's sync made who never signed in, the email they typed with their link; an account
// with an email keeps its own. It isn't verified: the link came from an admin, not by email.
func (s *Service[U]) giveEmail(ctx context.Context, u *U, email string) error {
	a := s.acct(u)
	if a.Email != "" {
		return nil
	}
	if strings.TrimSpace(email) == "" {
		return ErrEmailRequired
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if err := s.repo.JoinUser(ctx, a.ID, email); errors.Is(err, ErrConflict) {
		return ErrEmailTaken
	} else if err != nil {
		return err
	}
	a.Email = email
	s.Record(ctx, AuditEvent{Kind: AuditRegistered, Email: email})
	return nil
}
