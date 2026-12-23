package accounts

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"time"
)

// SignUpTTL is how long a sign-up's link works.
const SignUpTTL = 24 * time.Hour

var errVerifyFirst = errors.New("this server sends email: a sign-up verifies it first (SignUp)")

// registrationOpen refuses a sign-up while registration is off, or before the first admin exists.
func (s *Service[U]) registrationOpen(ctx context.Context) error {
	if !s.opts.Registration {
		return ErrRegistrationClosed
	}
	if n, err := s.repo.CountUsers(ctx); err != nil {
		return err
	} else if n == 0 {
		return ErrRegistrationClosed
	}
	return nil
}

// SignUp starts a sign-up on a server sending email: the account is made when the link mailed to the address is
// opened (VerifySignUp), so its email is verified. It answers at once and does the rest in the background, the same
// whatever the address: one with an account gets an email saying so instead of a link. With passwords off there is
// none: the passkey is made when the link is opened (VerifySignUpWithPasskey). The email is in language, as emailsIn
// reads it; one to an account that picked a language, in that one.
func (s *Service[U]) SignUp(ctx context.Context, email, name, username, password, language string) error {
	if err := s.localOff(); err != nil {
		return err
	}
	if s.opts.Mailer == nil {
		return ErrEmailDisabled
	}
	if err := s.registrationOpen(ctx); err != nil {
		return err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	u, err := s.profile(email, name, username)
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
	s.background("sign-up email", func() error { return s.sendSignUp(ctx, u, language) })
	return nil
}

func (s *Service[U]) sendSignUp(ctx context.Context, a Account, language string) error {
	owner, err := s.repo.GetUserByEmail(ctx, a.Email)
	o := s.acct(&owner)
	switch {
	case err == nil && o.BannedAt != nil:
		return nil
	case err == nil:
		subject, body := emailsIn(cmp.Or(o.Language, language)).signUpTaken.render(s.brand(ctx), "", s.opts.AppURL+"/forgot-password")
		return s.opts.Mailer.Send(ctx, o.Email, subject, body)
	case !errors.Is(err, ErrNotFound):
		return err
	}
	token, now := randomToken(32), s.now()
	if err := s.repo.ReplaceSignUp(ctx, SignUp{TokenHash: HashToken(token), Email: a.Email, Name: a.Name,
		Username: a.Username, PasswordHash: a.PasswordHash, CreatedAt: now, ExpiresAt: now.Add(SignUpTTL)}); err != nil {
		return err
	}
	subject, body := emailsIn(language).signUp.render(s.brand(ctx), "", s.opts.AppURL+"/verify-email#token="+url.QueryEscape(token))
	return s.opts.Mailer.Send(ctx, a.Email, subject, body)
}

// VerifySignUp makes the account of the sign-up whose link holds token, its email verified, and returns it with a
// session token. A link works once, while registration is open.
func (s *Service[U]) VerifySignUp(ctx context.Context, token string) (U, string, error) {
	if s.opts.PasswordsOff {
		var none U
		return none, "", ErrPasswordsOff
	}
	u, session, _, err := s.verifySignUp(ctx, token, nil)
	return u, session, err
}

// VerifySignUpWithPasskey is VerifySignUp signing in with a passkey made now; the recovery codes it brought come
// back too.
func (s *Service[U]) VerifySignUpWithPasskey(ctx context.Context, token string, p PasskeyAnswer) (U, string, []string, error) {
	return s.verifySignUp(ctx, token, &p)
}

func (s *Service[U]) verifySignUp(ctx context.Context, token string, p *PasskeyAnswer) (U, string, []string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", nil, err
	}
	var none U
	if err := s.registrationOpen(ctx); err != nil {
		return none, "", nil, err
	}
	c := &newAccount{passkey: p}
	var made Account
	if p != nil { // checked before the link is used
		if err := s.credential(&made, c); err != nil {
			return none, "", nil, err
		}
	}
	su, err := s.repo.ConsumeSignUp(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) {
		return none, "", nil, ErrInvalidSignUp
	}
	if err != nil {
		return none, "", nil, err
	}
	verified := s.now()
	var u U
	*s.acct(&u) = Account{ID: made.ID, Email: su.Email, Name: su.Name, Username: su.Username, PasswordHash: su.PasswordHash, EmailVerifiedAt: &verified}
	created, err := s.repo.CreateUser(ctx, u)
	if errors.Is(err, ErrUsernameTaken) { // taken since the sign-up: the link worked once, so the account page asks
		s.acct(&u).Username = ""
		created, err = s.repo.CreateUser(ctx, u)
	}
	u = created
	if errors.Is(err, ErrConflict) { // an invite or a provider made the account since
		return none, "", nil, ErrEmailTaken
	}
	if err != nil {
		return none, "", nil, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditRegistered, Email: s.acct(&u).Email, Detail: "email verified"})
	session, codes, err := s.signedUp(ctx, &u, c)
	return u, session, codes, err
}
