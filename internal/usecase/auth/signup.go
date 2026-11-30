package auth

import (
	"context"
	"errors"
	"net/url"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// SignUpTTL is how long a sign-up's link works.
const SignUpTTL = 24 * time.Hour

var errVerifyFirst = errors.New("this server sends email: a sign-up verifies it first (SignUp)")

// registrationOpen refuses a sign-up while registration is off, or before the first admin exists.
func (s *Service) registrationOpen(ctx context.Context) error {
	if !s.opts.Registration {
		return ErrRegistrationClosed
	}
	if n, err := s.repos.CountUsers(ctx); err != nil {
		return err
	} else if n == 0 {
		return ErrRegistrationClosed
	}
	return nil
}

// SignUp starts a sign-up on a server sending email: the account is made when the link mailed to the address is
// opened (VerifySignUp), so its email is verified. It answers at once and does the rest in the background, the same
// whatever the address: one with an account gets an email saying so instead of a link.
func (s *Service) SignUp(ctx context.Context, email, name, username, password string) error {
	if s.mailer == nil {
		return ErrEmailDisabled
	}
	if err := s.registrationOpen(ctx); err != nil {
		return err
	}
	email, err := normalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := s.newUser(email, name, username, password)
	if err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	s.bg.Go(func() {
		if err := s.sendSignUp(ctx, u); err != nil {
			s.log.Error("sign-up email", "err", err)
		}
	})
	return nil
}

func (s *Service) sendSignUp(ctx context.Context, u domain.User) error {
	owner, err := s.repos.GetUserByEmail(ctx, u.Email)
	switch {
	case err == nil && owner.BannedAt != nil:
		return nil
	case err == nil:
		subject, body := emailsIn(owner.Language).signUpTaken.render(s.opts.AppURL + "/forgot-password")
		return s.mailer.Send(ctx, owner.Email, subject, body)
	case !errors.Is(err, domain.ErrNotFound):
		return err
	}
	token, now := randomToken(32), s.now()
	if err := s.repos.ReplaceSignUp(ctx, domain.SignUp{TokenHash: hashToken(token), Email: u.Email, Name: u.Name,
		Username: u.Username, PasswordHash: u.PasswordHash, CreatedAt: now, ExpiresAt: now.Add(SignUpTTL)}); err != nil {
		return err
	}
	subject, body := emailsIn("").signUp.render(s.opts.AppURL + "/verify-email#token=" + url.QueryEscape(token))
	return s.mailer.Send(ctx, u.Email, subject, body)
}

// VerifySignUp makes the account of the sign-up whose link holds token, its email verified, and returns it with a
// session token. A link works once, while registration is open.
func (s *Service) VerifySignUp(ctx context.Context, token string) (domain.User, string, error) {
	if err := s.registrationOpen(ctx); err != nil {
		return domain.User{}, "", err
	}
	su, err := s.repos.ConsumeSignUp(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", ErrInvalidSignUp
	}
	if err != nil {
		return domain.User{}, "", err
	}
	verified := s.now()
	u := domain.User{Email: su.Email, Name: su.Name, Username: su.Username, PasswordHash: su.PasswordHash, EmailVerifiedAt: &verified}
	created, err := s.repos.CreateUser(ctx, u)
	if errors.Is(err, domain.ErrUsernameTaken) { // taken since the sign-up: the link worked once, so the account page asks
		u.Username = ""
		created, err = s.repos.CreateUser(ctx, u)
	}
	u = created
	if errors.Is(err, domain.ErrConflict) { // an invite or a provider made the account since
		return domain.User{}, "", ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRegistered, Email: u.Email, Detail: "email verified"})
	session, err := s.newSession(ctx, u.ID)
	return u, session, err
}
