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
// whatever the address: one with an account gets an email saying so instead of a link. With passwords off there is
// none: the passkey is made when the link is opened (VerifySignUpWithPasskey).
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
	u, err := profile(email, name, username)
	if err != nil {
		return err
	}
	if s.opts.PasswordsOff && password != "" {
		return ErrPasswordsOff
	} else if !s.opts.PasswordsOff {
		if u.PasswordHash, err = s.hash(password); err != nil {
			return err
		}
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
		subject, body := emailsIn(owner.Language).signUpTaken.render(s.brandName(ctx), s.opts.AppURL+"/forgot-password")
		return s.mailer.Send(ctx, owner.Email, subject, body)
	case !errors.Is(err, domain.ErrNotFound):
		return err
	}
	token, now := randomToken(32), s.now()
	if err := s.repos.ReplaceSignUp(ctx, domain.SignUp{TokenHash: hashToken(token), Email: u.Email, Name: u.Name,
		Username: u.Username, PasswordHash: u.PasswordHash, CreatedAt: now, ExpiresAt: now.Add(SignUpTTL)}); err != nil {
		return err
	}
	subject, body := emailsIn("").signUp.render(s.brandName(ctx), s.opts.AppURL+"/verify-email#token="+url.QueryEscape(token))
	return s.mailer.Send(ctx, u.Email, subject, body)
}

// VerifySignUp makes the account of the sign-up whose link holds token, its email verified, and returns it with a
// session token. A link works once, while registration is open.
func (s *Service) VerifySignUp(ctx context.Context, token string) (domain.User, string, error) {
	if s.opts.PasswordsOff {
		return domain.User{}, "", ErrPasswordsOff
	}
	u, session, _, err := s.verifySignUp(ctx, token, nil)
	return u, session, err
}

// VerifySignUpWithPasskey is VerifySignUp signing in with a passkey made now; the recovery codes it brought come
// back too.
func (s *Service) VerifySignUpWithPasskey(ctx context.Context, token string, p PasskeyAnswer) (domain.User, string, []string, error) {
	return s.verifySignUp(ctx, token, &p)
}

func (s *Service) verifySignUp(ctx context.Context, token string, p *PasskeyAnswer) (domain.User, string, []string, error) {
	if err := s.registrationOpen(ctx); err != nil {
		return domain.User{}, "", nil, err
	}
	c := &newAccount{passkey: p}
	var made domain.User
	if p != nil { // checked before the link is used
		if err := s.credential(&made, c); err != nil {
			return domain.User{}, "", nil, err
		}
	}
	su, err := s.repos.ConsumeSignUp(ctx, hashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", nil, ErrInvalidSignUp
	}
	if err != nil {
		return domain.User{}, "", nil, err
	}
	verified := s.now()
	u := domain.User{ID: made.ID, Email: su.Email, Name: su.Name, Username: su.Username, PasswordHash: su.PasswordHash, EmailVerifiedAt: &verified}
	created, err := s.repos.CreateUser(ctx, u)
	if errors.Is(err, domain.ErrUsernameTaken) { // taken since the sign-up: the link worked once, so the account page asks
		u.Username = ""
		created, err = s.repos.CreateUser(ctx, u)
	}
	u = created
	if errors.Is(err, domain.ErrConflict) { // an invite or a provider made the account since
		return domain.User{}, "", nil, ErrEmailTaken
	}
	if err != nil {
		return domain.User{}, "", nil, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRegistered, Email: u.Email, Detail: "email verified"})
	session, codes, err := s.signedUp(ctx, &u, c)
	return u, session, codes, err
}
