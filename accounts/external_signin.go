package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// signInWith signs in the account id is linked to at p, or makes one when p's policy says so. The provider stands in
// for the password: an account with a second factor gets *SecondStep.
func (s *Service[U]) signInWith(ctx context.Context, p Provider, id Identity) (U, string, error) {
	u, err := s.accountOf(ctx, p, id)
	if err != nil {
		var none U
		return none, "", err
	}
	return s.externalSession(ctx, u, p, id)
}

// accountOf is the account id is linked to at p, made when there is none and p's policy says so, with no session.
func (s *Service[U]) accountOf(ctx context.Context, p Provider, id Identity) (U, error) {
	var none U
	if id.Subject == "" || id.Issuer != "" && id.Issuer != p.Issuer {
		return none, s.noSubject(p)
	}
	if p.Policy == ProviderHome {
		if err := s.notLeft(ctx); err != nil {
			return none, err
		}
	}
	i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject)
	if errors.Is(err, ErrNotFound) {
		return s.createWith(ctx, p, id)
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
	if p.Policy == ProviderHome {
		if err := s.homeRefuses(u, id); err != nil {
			return none, err
		}
		if s.acct(&u).Email == "" { // a person the sync made, here for the first time
			u, err = s.join(ctx, p, u, id)
		} else {
			u, err = s.followHomeEmail(ctx, u, id)
		}
		if err != nil {
			return none, err
		}
	}
	if err := s.repo.IdentityUsed(ctx, i.ID, id.Email, s.now()); err != nil {
		s.log.Warn("identity used", "err", err)
	}
	return u, nil
}

// noSubject is a sign-in without a subject, or another issuer's.
func (s *Service[U]) noSubject(p Provider) error {
	if p.Policy == ProviderHome {
		return ErrHomeEmailMissing
	}
	return ErrProviderRefused
}

// createWith makes an account for someone no account is linked to, as p's policy says: never by linking one with the
// same email, which its owner does while signed in to it (or, at the home provider, with its password: LinkHome).
func (s *Service[U]) createWith(ctx context.Context, p Provider, id Identity) (U, error) {
	var none U
	email, err := s.newEmail(ctx, p, id)
	if err != nil {
		return none, err
	}
	name := strings.TrimSpace(id.Name)
	if r := []rune(name); len(r) > MaxName {
		name = string(r[:MaxName])
	}
	var u U
	a := s.acct(&u)
	a.Email, a.Name = email, name
	if p.Policy == ProviderCreate {
		verified := s.now()
		a.EmailVerifiedAt = &verified
	}
	if s.opts.Usernames {
		a.Username, _ = s.Username(id.Username) // the provider's when it's one, else none: its owner picks one later
	}
	// A home provider that isn't kipitid may become it: the account then owes kipitid a link, so kipitid's sync
	// never widens who sees the items it made meanwhile.
	a.LinkOwed = p.Policy == ProviderHome && s.opts.Kipitid == nil
	ext := ExternalIdentity{Issuer: p.Issuer, Subject: id.Subject, Email: id.Email}
	created, err := s.repo.CreateExternalUser(ctx, u, ext)
	if errors.Is(err, ErrUsernameTaken) {
		a.Username = ""
		created, err = s.repo.CreateExternalUser(ctx, u, ext)
	}
	if errors.Is(err, ErrConflict) {
		return s.createdMeanwhile(ctx, p, id)
	}
	if err != nil {
		return none, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRegistered, Email: s.acct(&created).Email, Detail: p.Name})
	return created, nil
}

// createdMeanwhile is a sign-in whose account couldn't be made: the email got an account while the browser was at the
// provider, or, at the home provider, a sign-in alongside made it, or the sync made the person: they sign in.
func (s *Service[U]) createdMeanwhile(ctx context.Context, p Provider, id Identity) (U, error) {
	var none U
	if p.Policy != ProviderHome {
		return none, ErrExternalEmailTaken
	}
	if _, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject); err == nil {
		return s.accountOf(ctx, p, id)
	}
	return none, ErrHomeEmailTaken
}

// newEmail is id's email for a new account at p, as its policy says.
func (s *Service[U]) newEmail(ctx context.Context, p Provider, id Identity) (string, error) {
	switch p.Policy {
	case ProviderCreate:
		email, err := NormalizeEmail(id.Email)
		if err != nil || !id.EmailVerified {
			return "", ErrExternalUnverified
		}
		if _, host, _ := strings.Cut(email, "@"); len(p.Domains) > 0 && !slices.Contains(p.Domains, host) {
			return "", ErrExternalDomain
		}
		if _, err := s.repo.GetUserByEmail(ctx, email); err == nil {
			return "", ErrExternalEmailTaken
		} else if !errors.Is(err, ErrNotFound) {
			return "", err
		}
		return email, nil
	case ProviderHome:
		return s.homeEmail(ctx, id)
	}
	return "", ErrExternalNotLinked
}

// externalSession signs u in through p: the provider stands in for the password, so an account with a second factor
// passes it next. The session dates from when the person signed in there, so an app's max_age counts from then.
func (s *Service[U]) externalSession(ctx context.Context, u U, p Provider, id Identity) (U, string, error) {
	var none U
	a := s.acct(&u)
	if p.Policy == ProviderHome {
		if err := s.settle(ctx, u); err != nil {
			return none, "", err
		}
		if err := s.setHomeAdmin(ctx, a, p, id.Admin); err != nil {
			return none, "", err
		}
		// The session is admin as the store says now: an admin of the app's own stays one.
		id.Admin = a.IsAdmin()
	}
	if a.MFA {
		return none, "", s.secondStep(ctx, u, amrExternal, "", &providerSession{id: id, home: p.Policy == ProviderHome})
	}
	_ = s.repo.DeleteExpiredSessions(ctx)
	token, err := s.startProviderSession(ctx, a.ID, []string{amrExternal}, s.signedInAt(id.AuthTime), id, p.Policy == ProviderHome)
	if err != nil {
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignIn, Email: a.Email, Detail: amrExternal + " " + p.Name})
	return u, token, nil
}

// signedInAt is when a provider's sign-in counts from: its auth time, but never ahead of the app's clock. One that
// didn't say counts as long ago as a session lasts, so no max_age, revoke or re-auth window takes it for recent.
func (s *Service[U]) signedInAt(authTime time.Time) time.Time {
	at := s.now()
	switch {
	case authTime.IsZero():
		at = at.Add(-SessionTTL)
	case authTime.Before(at):
		at = authTime
	}
	return at
}

// providerSession is what a provider said at a sign-in, for the session it starts: the home provider's admin, ID
// token and SID.
type providerSession struct {
	id Identity
	// home is a sign-in at the home provider: kipitid's bans and sign-outs still apply at the second step.
	home bool
	// link hands the account over to the home provider once its second factor passes (LinkHome).
	link *ExternalIdentity
}

// startProviderSession starts a session signed in the ways amr says, at signedIn, keeping what id says of it. A home
// sign-in's second factor is the provider's alone (id.MFA), passed at signedIn: one passed here doesn't count.
func (s *Service[U]) startProviderSession(ctx context.Context, userID string, amr []string, signedIn time.Time, id Identity, home bool) (string, error) {
	sess := Session{UserID: userID, AMR: amr, CreatedAt: signedIn, IDToken: id.IDToken, SID: id.SID, Admin: id.Admin}
	if home {
		sess.AMR = slices.DeleteFunc(slices.Clone(amr), func(m string) bool { return m == amrMFA })
		if id.MFA {
			sess.AMR, sess.MFAAt = append(sess.AMR, amrMFA), &signedIn
		}
	}
	token, err := s.startSessionWith(ctx, sess)
	if err != nil || !home {
		return token, err
	}
	// Checked after the write, for a second step passed once the app left the provider too: a leave alongside ends the
	// session, or shows here.
	if err := s.notLeft(ctx); err != nil {
		return "", errors.Join(err, s.repo.DeleteSession(context.WithoutCancel(ctx), HashToken(token)))
	}
	return token, nil
}

// atHome is whether sess was signed in at the home provider, whose accounts' second factor is its own.
func (s *Service[U]) atHome(sess Session) bool {
	return s.opts.Home != nil && slices.Contains(sess.AMR, amrExternal)
}

// flowUser is the account that started f, still signed in in the session it started from.
func (s *Service[U]) flowUser(ctx context.Context, f externalFlow) (U, error) {
	var none U
	sess, err := s.repo.GetSession(ctx, f.sessionHash)
	if errors.Is(err, ErrNotFound) || err == nil && sess.UserID != f.userID {
		return none, ErrExternalExpired
	}
	if err != nil {
		return none, err
	}
	return s.repo.GetUser(ctx, f.userID)
}

// link links the identity to the account that started the flow, still signed in.
func (s *Service[U]) link(ctx context.Context, p Provider, f externalFlow, id Identity) (U, error) {
	var none U
	u, err := s.flowUser(ctx, f)
	if err != nil {
		return none, err
	}
	a := s.acct(&u)
	if i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject); err == nil {
		if i.UserID == a.ID {
			return u, nil
		}
		return none, ErrExternalLinkedElsewhere
	} else if !errors.Is(err, ErrNotFound) {
		return none, err
	}
	_, err = s.repo.LinkIdentity(ctx, ExternalIdentity{UserID: a.ID, Issuer: p.Issuer, Subject: id.Subject, Email: id.Email})
	if errors.Is(err, ErrConflict) {
		return none, ErrExternalLinkedElsewhere
	}
	if err != nil {
		return none, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditExternalLinked, Email: a.Email, Detail: p.Name})
	return u, nil
}

// acceptExternalInvite creates the invited account, with no password, linked to the identity, and signs it in.
func (s *Service[U]) acceptExternalInvite(ctx context.Context, p Provider, f externalFlow, id Identity) (U, string, error) {
	var none U
	if _, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject); err == nil {
		return none, "", ErrExternalLinkedElsewhere
	} else if !errors.Is(err, ErrNotFound) {
		return none, "", err
	}
	var u U
	a := s.acct(&u)
	a.Name, a.Username = f.name, f.username
	u, err := s.repo.AcceptExternalInvite(ctx, HashToken(f.invite), u, ExternalIdentity{Issuer: p.Issuer, Subject: id.Subject, Email: id.Email})
	switch {
	case errors.Is(err, ErrNotFound):
		return none, "", ErrInvalidInvite
	case errors.Is(err, ErrUsernameTaken):
		return none, "", err
	case errors.Is(err, ErrConflict):
		return none, "", ErrEmailTaken
	case err != nil:
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditInviteAccepted, Email: s.acct(&u).Email, Detail: p.Name})
	return s.externalSession(ctx, u, p, id)
}

// confirm records the confirmation of the account that started f, if the identity is its own.
func (s *Service[U]) confirm(ctx context.Context, p Provider, f externalFlow, id Identity) (U, error) {
	var none U
	u, err := s.flowUser(ctx, f)
	if err != nil {
		return none, err
	}
	a := s.acct(&u)
	i, err := s.repo.GetIdentity(ctx, p.Issuer, id.Subject)
	if errors.Is(err, ErrNotFound) || err == nil && i.UserID != a.ID {
		return none, ErrExternalNotYours
	}
	if err != nil {
		return none, err
	}
	if err := s.repo.SetSessionConfirmed(ctx, f.sessionHash, s.now()); err != nil {
		return none, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditStepUp, Email: a.Email, Detail: amrExternal + " " + p.Name})
	return u, nil
}
