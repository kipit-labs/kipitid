package auth

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ChangePassword replaces the signed-in user's password once they give the current one, and signs out their other
// sessions.
func (s *Service) ChangePassword(ctx context.Context, me domain.User, current domain.Session, old, password string) error {
	if s.opts.PasswordsOff {
		return ErrPasswordsOff
	}
	if err := s.confirmIdentity(ctx, me, current, old); err != nil {
		return err
	}
	if err := s.setPassword(ctx, me.ID, password, current.TokenHash); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasswordChanged, Email: me.Email})
	return nil
}

// RequestPasswordReset emails a reset link to the account, if there is one. It answers at once and does the rest in
// the background, so neither the time it takes nor a mail server down tells who has an account; unknown and banned
// emails get nothing. Without a mail server it fails with ErrEmailDisabled: an admin hands out the link instead.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	if s.mailer == nil {
		return ErrEmailDisabled
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	s.bg.Go(func() {
		if err := s.sendReset(ctx, email); err != nil {
			s.log.Error("password reset email", "err", err)
		}
	})
	return nil
}

func (s *Service) sendReset(ctx context.Context, email string) error {
	u, err := s.repos.GetUserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || u.BannedAt != nil {
		return err
	}
	prev, err := s.repos.GetReset(ctx, u.ID)
	if err == nil && s.now().Before(prev.CreatedAt.Add(resetCooldown)) {
		return nil
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	link, err := s.issueReset(ctx, u.ID, ResetTTL, false)
	if err != nil {
		return err
	}
	set := emailsIn(u.Language)
	subject, body := set.passwordReset.render(s.brandName(ctx), link)
	if s.opts.PasswordsOff {
		subject, body = set.passkeyReset.render(s.brandName(ctx), link)
	} else {
		body = set.withProviders(body, s.passwordlessVia(ctx, u))
	}
	if err := s.mailer.Send(ctx, u.Email, subject, body); err != nil {
		// An undelivered link must not hold the cooldown.
		_ = s.repos.DeleteResets(ctx, u.ID)
		return err
	}
	return nil
}

// PasswordLink is, for an admin, a link where user id chooses a new password, which is how people who forgot theirs
// get back in. With email on it goes to them alone and link is "": an admin never holds a way into someone's
// account. Without email the admin copies it to them. Not for admins: another admin would take their account.
func (s *Service) PasswordLink(ctx context.Context, me domain.User, id string) (link string, emailed bool, err error) {
	u, err := s.other(ctx, me, id)
	switch {
	case err != nil:
		return "", false, err
	case u.BannedAt != nil:
		return "", false, ErrBannedUser
	case u.IsAdmin():
		return "", false, ErrAdminUser
	}
	if link, err = s.issueReset(ctx, u.ID, AdminResetTTL, false); err != nil {
		return "", false, err
	}
	if s.mailer != nil {
		set := emailsIn(u.Language)
		subject, body := set.adminReset.render(s.brandName(ctx), link)
		if s.opts.PasswordsOff {
			subject, body = set.adminPasskeyReset.render(s.brandName(ctx), link)
		} else {
			body = set.withProviders(body, s.passwordlessVia(ctx, u))
		}
		if err := s.mailer.Send(ctx, u.Email, subject, body); err != nil {
			_ = s.repos.DeleteResets(context.WithoutCancel(ctx), u.ID)
			return "", false, err
		}
		link, emailed = "", true
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasswordLink, Email: u.Email, Actor: me.Email})
	return link, emailed, nil
}

// issueReset stores a new reset token for the user, replacing any earlier one, and returns its link; a recovery one
// removes the second factors when used. The token rides in the fragment, which browsers never send: it stays out of
// access logs and Referer headers.
func (s *Service) issueReset(ctx context.Context, userID string, ttl time.Duration, recovery bool) (string, error) {
	token, now := randomToken(32), s.now()
	r := domain.PasswordReset{TokenHash: hashToken(token), UserID: userID, CreatedAt: now, ExpiresAt: now.Add(ttl), Recovery: recovery}
	if err := s.repos.ReplaceReset(ctx, r); err != nil {
		return "", err
	}
	return s.opts.AppURL + "/reset-password#token=" + url.QueryEscape(token), nil
}

// ResetPassword consumes a reset link, sets the new password, signs out every session and signs the user in. With a
// second factor, all of that waits for it to pass (FinishSignIn): the link proves the email, not the second factor.
func (s *Service) ResetPassword(ctx context.Context, token, password string) (domain.User, string, error) {
	if s.opts.PasswordsOff { // the link adds a passkey instead (RecoverWithPasskey)
		return domain.User{}, "", ErrPasswordsOff
	}
	// Checked first, so a rejected password doesn't burn the link.
	if err := checkPassword(password); err != nil {
		return domain.User{}, "", err
	}
	r, err := s.repos.ConsumeReset(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", ErrInvalidReset
	}
	if err != nil {
		return domain.User{}, "", err
	}
	u, err := s.repos.GetUser(ctx, r.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", ErrInvalidReset
	}
	if err != nil {
		return domain.User{}, "", err
	}
	if u.BannedAt != nil {
		return domain.User{}, "", banned(u.BanReason)
	}
	hash, err := s.hash(password)
	if err != nil {
		return domain.User{}, "", err
	}
	if r.Recovery {
		if err := s.removeSecondFactors(ctx, u); err != nil {
			return domain.User{}, "", err
		}
		u.MFA = false
	}
	if u.MFA {
		return domain.User{}, "", s.secondStep(ctx, u, amrPassword, hash)
	}
	if err := s.resetTo(ctx, u, hash); err != nil {
		return domain.User{}, "", err
	}
	session, err := s.newSession(ctx, u.ID)
	return u, session, err
}

// resetTo sets the password hash a reset link chose, signing out every session.
func (s *Service) resetTo(ctx context.Context, u domain.User, hash string) error {
	if err := s.storePassword(ctx, u.ID, hash, ""); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasswordReset, Email: u.Email})
	return nil
}

// setPassword stores a new password and signs out every session but keep's ("" for all), so whoever knew the old
// one is out; pending reset links and sign-ins waiting for their second factor die with it.
func (s *Service) setPassword(ctx context.Context, userID, password, keep string) error {
	hash, err := s.hash(password)
	if err != nil {
		return err
	}
	return s.storePassword(ctx, userID, hash, keep)
}

func (s *Service) storePassword(ctx context.Context, userID, hash, keep string) error {
	if err := s.repos.UpdatePassword(ctx, userID, hash); err != nil {
		return err
	}
	if err := s.repos.DeleteUserSessions(ctx, userID, keep); err != nil {
		return err
	}
	s.dropPending(userID)
	return s.repos.DeleteResets(ctx, userID)
}
