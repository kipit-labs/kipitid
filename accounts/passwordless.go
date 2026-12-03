package accounts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// purposeNewAccount is a passkey ceremony for an account not made yet: setup, sign-up or an invite.
const purposeNewAccount = "new-account"

// PasskeyAnswer is the passkey the browser made for a NewAccountOptions ceremony, and its name.
type PasskeyAnswer struct {
	Ceremony   string          `json:"ceremony"`
	Name       string          `json:"passkeyName"`
	Credential json.RawMessage `json:"credential"`
}

// newAccount is what a new account signs in with: a password, or a passkey (made, once its ceremony passed).
type newAccount struct {
	password string
	passkey  *PasskeyAnswer
	made     Passkey
}

// NewAccountOptions starts making a passkey for an account the next request makes (setup, sign-up, an invite): its
// ID is chosen now, since the passkey holds it. label is how the device lists the passkey (an email or a username),
// name the person's.
func (s *Service[U]) NewAccountOptions(label, name string) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, s.errPasskeysOff()
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxName {
		return Ceremony{}, ErrNameTooLong
	}
	label = strings.TrimSpace(label)
	if label == "" { // the device needs one: a sign-up's link knows the email, the page doesn't
		label = cmp.Or(name, s.opts.Name)
	}
	a := Account{ID: s.opts.NewID(), Email: truncate(label, maxEmailBytes), Name: name}
	options, state, err := s.opts.Passkeys.BeginRegistration(a, nil)
	return s.begin(purposeNewAccount, a.ID, options, state, err)
}

// profile checks a new account's name and username.
func (s *Service[U]) profile(email, name, username string) (Account, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > MaxName {
		return Account{}, ErrNameTooLong
	}
	if !s.opts.Usernames {
		return Account{Email: email, Name: name}, nil
	}
	username, err := s.Username(username)
	if err != nil {
		return Account{}, err
	}
	return Account{Email: email, Name: name, Username: username}, nil
}

// newUser checks a new account's name and username, and how it signs in (credential).
func (s *Service[U]) newUser(email, name, username string, c *newAccount) (U, error) {
	var u U
	a, err := s.profile(email, name, username)
	if err != nil {
		return u, err
	}
	if err := s.credential(&a, c); err != nil {
		return u, err
	}
	*s.acct(&u) = a
	return u, nil
}

// credential sets how the new account a signs in: hashes its password, or checks the passkey made for it and takes
// the ID the passkey holds.
func (s *Service[U]) credential(a *Account, c *newAccount) error {
	if c.passkey == nil {
		if s.opts.PasswordsOff {
			return ErrPasswordsOff
		}
		hash, err := s.hash(c.password)
		a.PasswordHash = hash
		return err
	}
	p := c.passkey
	if name := strings.TrimSpace(p.Name); name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return ErrPasskeyName
	}
	cer, _, ok := s.ceremonies.take(p.Ceremony)
	if !ok || cer.purpose != purposeNewAccount || s.opts.Passkeys == nil {
		return ErrPasskeyRefused
	}
	a.ID = cer.userID
	made, err := s.opts.Passkeys.FinishRegistration(*a, nil, cer.state, p.Credential)
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return ErrPasskeyRefused
	}
	made.Name = strings.TrimSpace(p.Name)
	c.made = made
	return nil
}

// signedUp signs the account just made (u) in: with its passkey, saved now with the recovery codes it brings, it has
// passed a second factor, and u has one.
func (s *Service[U]) signedUp(ctx context.Context, u *U, c *newAccount) (string, []string, error) {
	a := s.acct(u)
	if c.passkey == nil {
		token, err := s.newSession(ctx, a.ID)
		return token, nil, err
	}
	c.made.UserID = a.ID
	p, err := s.repo.CreatePasskey(ctx, c.made)
	if errors.Is(err, ErrConflict) {
		return "", nil, ErrPasskeyExists
	} else if err != nil {
		return "", nil, err
	}
	a.MFA = true
	s.Record(ctx, AuditEvent{Kind: AuditPasskeyAdded, Email: a.Email, Detail: p.Name})
	codes, hashes := newRecoveryCodes()
	if _, err := s.repo.AddRecoveryCodes(ctx, a.ID, hashes); err != nil {
		return "", nil, err
	}
	token, err := s.startSession(ctx, a.ID, []string{p.AMR(), amrMFA}, s.now())
	return token, codes, err
}
