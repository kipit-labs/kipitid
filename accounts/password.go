package accounts

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// ChangePassword replaces the signed-in account's password once they give the current one, and signs out their other
// sessions.
func (s *Service[U]) ChangePassword(ctx context.Context, me U, current Session, old, password string) error {
	if s.opts.PasswordsOff {
		return ErrPasswordsOff
	}
	if err := s.localOff(); err != nil {
		return err
	}
	m := s.acct(&me)
	if err := s.notAtHome(ctx, m.ID); err != nil {
		return err
	}
	if err := s.confirmIdentity(ctx, m, current, old); err != nil {
		return err
	}
	if err := s.setPassword(ctx, m.ID, password, current.TokenHash); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasswordChanged, Email: m.Email})
	return nil
}

// RequestPasswordReset emails a reset link to the account, if there is one. It answers at once and does the rest in
// the background, so neither the time it takes nor a mail server down tells who has an account; unknown and banned
// emails get nothing. Without a mail server it fails with ErrEmailDisabled: an admin hands out the link instead.
func (s *Service[U]) RequestPasswordReset(ctx context.Context, email string) error {
	if err := s.localOff(); err != nil {
		return err
	}
	if s.opts.Mailer == nil {
		return ErrEmailDisabled
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	s.background("password reset email", func() error { return s.sendReset(ctx, email) })
	return nil
}

func (s *Service[U]) sendReset(ctx context.Context, email string) error {
	u, err := s.repo.GetUserByEmail(ctx, email)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	a := s.acct(&u)
	if err != nil || a.BannedAt != nil {
		return err
	}
	if home, err := s.homeOnly(ctx, a.ID); err != nil || home {
		return err
	}
	prev, err := s.repo.GetReset(ctx, a.ID)
	if err == nil && s.now().Before(prev.CreatedAt.Add(resetCooldown)) {
		return nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	link, err := s.issueReset(ctx, a, ResetTTL, false)
	if err != nil {
		return err
	}
	set := emailsIn(a.Language)
	subject, body := set.passwordReset.render(s.brand(ctx), "", link)
	if s.opts.PasswordsOff {
		subject, body = set.passkeyReset.render(s.brand(ctx), "", link)
	} else {
		body = set.withProviders(body, s.signsInWith(ctx, a))
	}
	if err := s.opts.Mailer.Send(ctx, a.Email, subject, body); err != nil {
		// An undelivered link must not hold the cooldown.
		_ = s.repo.DeleteResets(ctx, a.ID)
		return err
	}
	return nil
}

// PasswordLink is, for an admin, a link where account id chooses a new password, which is how people who forgot
// theirs get back in. With email on it goes to them alone and link is "": an admin never holds a way into someone's
// account. Without email, the server's or theirs, the admin copies it to them. Not for admins: another admin
// would take their account. Nor for an account the home provider signs in (ErrAtProvider): its password is there.
func (s *Service[U]) PasswordLink(ctx context.Context, me U, id string) (link string, emailed bool, err error) {
	if err := s.localOff(); err != nil {
		return "", false, err
	}
	u, err := s.Other(ctx, me, id)
	a := s.acct(&u)
	switch {
	case err != nil:
		return "", false, err
	case a.BannedAt != nil:
		return "", false, ErrBannedUser
	case a.IsAdmin():
		return "", false, ErrAdminUser
	}
	if err := s.notAtHome(ctx, a.ID); err != nil {
		return "", false, err
	}
	if link, err = s.issueReset(ctx, a, AdminResetTTL, false); err != nil {
		return "", false, err
	}
	event := AuditEvent{Kind: AuditPasswordLink, Email: a.Email, Actor: s.acct(&me).Email}
	if a.Email == "" {
		event.Detail = a.Name
	} else if s.opts.Mailer != nil {
		set := emailsIn(a.Language)
		subject, body := set.adminReset.render(s.brand(ctx), "", link)
		if s.opts.PasswordsOff {
			subject, body = set.adminPasskeyReset.render(s.brand(ctx), "", link)
		} else {
			body = set.withProviders(body, s.signsInWith(ctx, a))
		}
		if err := s.opts.Mailer.Send(ctx, a.Email, subject, body); err != nil {
			_ = s.repo.DeleteResets(context.WithoutCancel(ctx), a.ID)
			return "", false, err
		}
		link, emailed = "", true
	}
	s.Record(ctx, event)
	return link, emailed, nil
}

// issueReset stores a new reset token for the account, replacing any earlier one, and returns its link; a recovery
// one removes the second factors when used. The token rides in the fragment, which browsers never send: it stays out
// of access logs and Referer headers.
func (s *Service[U]) issueReset(ctx context.Context, a *Account, ttl time.Duration, recovery bool) (string, error) {
	token, now := randomToken(32), s.now()
	r := PasswordReset{TokenHash: HashToken(token), UserID: a.ID, CreatedAt: now, ExpiresAt: now.Add(ttl), Recovery: recovery}
	if err := s.repo.ReplaceReset(ctx, r); err != nil {
		return "", err
	}
	link := s.opts.AppURL + "/reset-password#token=" + url.QueryEscape(token)
	if a.Email == "" {
		link += "&email=1" // the page asks for one at once
	}
	return link, nil
}

// ResetPassword consumes a reset link, sets the new password, signs out every session and signs the account in. With
// a second factor, all of that waits for it to pass (FinishSignIn): the link proves the email, not the second factor.
// email is for an account with none yet (ErrEmailRequired without), and ignored for any other.
func (s *Service[U]) ResetPassword(ctx context.Context, token, password, email string) (U, string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", err
	}
	var none U
	if s.opts.PasswordsOff { // the link adds a passkey instead (RecoverWithPasskey)
		return none, "", ErrPasswordsOff
	}
	// Checked first, so a rejected password doesn't burn the link.
	if err := checkPassword(password); err != nil {
		return none, "", err
	}
	// Nor does an email refused.
	_, u, err := s.resetUser(ctx, token)
	if err != nil {
		return none, "", err
	}
	if err := s.giveEmail(ctx, &u, email); err != nil {
		return none, "", err
	}
	r, err := s.repo.ConsumeReset(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return none, "", ErrInvalidReset
	}
	if err != nil {
		return none, "", err
	}
	a := s.acct(&u)
	hash, err := s.hash(password)
	if err != nil {
		return none, "", err
	}
	if r.Recovery {
		if err := s.removeSecondFactors(ctx, a); err != nil {
			return none, "", err
		}
		a.MFA = false
	}
	if a.MFA {
		return none, "", s.secondStep(ctx, u, amrPassword, hash, nil)
	}
	if err := s.resetTo(ctx, a, hash); err != nil {
		return none, "", err
	}
	session, err := s.newSession(ctx, a.ID)
	return u, session, err
}

// resetTo sets the password hash a reset link chose, signing out every session.
func (s *Service[U]) resetTo(ctx context.Context, a *Account, hash string) error {
	if err := s.storePassword(ctx, a.ID, hash, ""); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasswordReset, Email: a.Email})
	return nil
}

// setPassword stores a new password and signs out every session but keep's ("" for all), so whoever knew the old
// one is out; pending reset links and sign-ins waiting for their second factor die with it.
func (s *Service[U]) setPassword(ctx context.Context, userID, password, keep string) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	return s.storePassword(ctx, userID, hash, keep)
}

func (s *Service[U]) storePassword(ctx context.Context, userID, hash, keep string) error {
	if err := s.repo.UpdatePassword(ctx, userID, hash); err != nil {
		return err
	}
	if err := s.endSessions(ctx, userID, keep); err != nil {
		return err
	}
	s.dropPending(userID)
	return s.repo.DeleteResets(ctx, userID)
}
