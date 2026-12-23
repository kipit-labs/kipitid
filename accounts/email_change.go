package accounts

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// emailChange is a change of address waiting for its link to be opened, kept by its token's hash.
// shortcut: in memory, a restart drops it and the person asks again; a table if links must outlive restarts.
type emailChange struct {
	userID, email string
}

// ChangeEmail moves me's account to email once they confirm it's them, as for any change to how it signs in
// (ChangeFactors): resets go to the address. A server sending email mails a link to the new address first and leaves
// the account as it is until ConfirmEmail (verify is then true); without one the change is made at once, the address
// unverified. An account the home provider signs in changes it there (ErrAtProvider).
func (s *Service[U]) ChangeEmail(ctx context.Context, me U, sess Session, email, password string) (u U, verify bool, err error) {
	var none U
	if err := s.localOff(); err != nil {
		return none, false, err
	}
	a := s.acct(&me)
	if err := s.notAtHome(ctx, a.ID); err != nil {
		return none, false, err
	}
	if email, err = NormalizeEmail(email); err != nil {
		return none, false, err
	}
	if err := s.ChangeFactors(ctx, me, sess, &password); err != nil {
		return none, false, err
	}
	// Told only past the password: a stolen session can't ask who has an account.
	if _, err := s.repo.GetUserByEmail(ctx, email); err == nil {
		return none, false, ErrEmailTaken
	} else if !errors.Is(err, ErrNotFound) {
		return none, false, err
	}
	s.dropEmailChange(a.ID)
	if s.opts.Mailer == nil {
		u, err = s.setEmail(ctx, me, email, nil)
		return u, false, err
	}
	token := randomToken(32)
	s.emailChanges.put(HashToken(token), emailChange{userID: a.ID, email: email}, s.now().Add(ResetTTL))
	subject, body := emailsIn(a.Language).emailChange.render(s.brand(ctx), "", s.opts.AppURL+"/confirm-email#token="+url.QueryEscape(token))
	if err := s.opts.Mailer.Send(ctx, email, subject, body); err != nil {
		s.dropEmailChange(a.ID)
		return none, false, err
	}
	return me, true, nil
}

// ConfirmEmail makes the change of address whose link holds token, the new address verified, and tells the old one.
// Only signed in to the account that asked: a link mailed to a mistyped address gives whoever gets it nothing.
func (s *Service[U]) ConfirmEmail(ctx context.Context, me U, token string) (U, error) {
	var none U
	if err := s.localOff(); err != nil {
		return none, err
	}
	a := s.acct(&me)
	key := HashToken(token)
	if c, ok := s.emailChanges.peek(key); !ok || c.userID != a.ID {
		return none, ErrInvalidEmailChange
	}
	if err := s.notAtHome(ctx, a.ID); err != nil {
		return none, err
	}
	c, _, ok := s.emailChanges.take(key)
	if !ok {
		return none, ErrInvalidEmailChange
	}
	old, lang, now := a.Email, a.Language, s.now()
	u, err := s.setEmail(ctx, me, c.email, &now)
	if err != nil {
		return none, err
	}
	if s.opts.Mailer != nil {
		ctx = context.WithoutCancel(ctx)
		s.background("email changed notice", func() error {
			subject, body := emailsIn(lang).emailChanged.render(s.brand(ctx), "", c.email)
			return s.opts.Mailer.Send(ctx, old, subject, body)
		})
	}
	return u, nil
}

// setEmail makes email u's address, verified at verifiedAt (nil: not), and records it.
func (s *Service[U]) setEmail(ctx context.Context, u U, email string, verifiedAt *time.Time) (U, error) {
	a := s.acct(&u)
	if err := s.repo.SetEmail(ctx, a.ID, email, verifiedAt); errors.Is(err, ErrConflict) { // taken meanwhile
		return u, ErrEmailTaken
	} else if err != nil {
		return u, err
	}
	detail := a.Email + " → " + email
	a.Email, a.EmailVerifiedAt = email, verifiedAt
	s.Record(ctx, AuditEvent{Kind: AuditEmailChanged, Email: email, Detail: detail})
	return u, nil
}

// followHomeEmail gives u, an account the home provider signs in, the address it has there now. One it can't take
// (not an address, another account's) leaves the account its own: the sign-in goes by the subject.
func (s *Service[U]) followHomeEmail(ctx context.Context, u U, id Identity) (U, error) {
	if email, err := NormalizeEmail(id.Email); err == nil && email != s.acct(&u).Email {
		followed, err := s.setEmail(ctx, u, email, nil)
		if !errors.Is(err, ErrEmailTaken) {
			return followed, err
		}
		s.log.Warn("the home provider's new email is another account's here: the old one stays", "user", s.acct(&u).ID)
	}
	return u, nil
}

func (s *Service[U]) dropEmailChange(userID string) {
	s.emailChanges.drop(func(c emailChange) bool { return c.userID == userID })
}

// endSessions signs account userID out but for the session of keep ("" for none), and drops the change of address
// waiting: whoever asked for it may be whom this puts out.
func (s *Service[U]) endSessions(ctx context.Context, userID, keep string) error {
	if err := s.repo.DeleteUserSessions(ctx, userID, keep); err != nil {
		return err
	}
	s.dropEmailChange(userID)
	s.sessionsEnded(ctx, userID)
	return nil
}
