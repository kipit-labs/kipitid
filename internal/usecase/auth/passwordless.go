package auth

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// ErrPasswordsOff refuses a password on a passkey-only instance (KIPITID_PASSWORDS=false).
var ErrPasswordsOff = domain.Coded(domain.ErrForbidden, "passwords_off", "passwords are off here: use a passkey")

// purposeNewAccount is a passkey ceremony for an account not made yet: setup, sign-up or an invite.
const purposeNewAccount = "new-account"

// NewPasskey is the passkey the browser made for a NewAccountOptions ceremony, and its name.
type PasskeyAnswer struct {
	Ceremony   string          `json:"ceremony"`
	Name       string          `json:"passkeyName"`
	Credential json.RawMessage `json:"credential"`
}

// newAccount is what a new account signs in with: a password, or a passkey (made, once its ceremony passed).
type newAccount struct {
	password string
	passkey  *PasskeyAnswer
	made     domain.Passkey
}

// NewAccountOptions starts making a passkey for an account the next request makes (setup, sign-up, an invite): its
// ID is chosen now, since the passkey holds it. label is how the device lists the passkey (an email or a username),
// name the person's.
func (s *Service) NewAccountOptions(label, name string) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, ErrPasskeysOff
	}
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxNameLength {
		return Ceremony{}, ErrNameTooLong
	}
	label = strings.TrimSpace(label)
	if label == "" { // the device needs one: a sign-up's link knows the email, the page doesn't
		label = cmp.Or(name, "kipitid")
	}
	u := domain.User{ID: ids.New(), Email: truncate(label, 254), Name: name}
	options, state, err := s.opts.Passkeys.BeginRegistration(u, nil)
	return s.begin(purposeNewAccount, u.ID, options, state, err)
}

// profile checks a new account's name and username.
func profile(email, name, username string) (domain.User, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxNameLength {
		return domain.User{}, ErrNameTooLong
	}
	username, err := Username(username)
	if err != nil {
		return domain.User{}, err
	}
	return domain.User{Email: email, Name: name, Username: username}, nil
}

// newUser checks a new account's name and username, and how it signs in (credential).
func (s *Service) newUser(email, name, username string, c *newAccount) (domain.User, error) {
	u, err := profile(email, name, username)
	if err != nil {
		return domain.User{}, err
	}
	return u, s.credential(&u, c)
}

// credential sets how the new account u signs in: hashes its password, or checks the passkey made for it and takes
// the ID the passkey holds.
func (s *Service) credential(u *domain.User, c *newAccount) error {
	if c.passkey == nil {
		if s.opts.PasswordsOff {
			return ErrPasswordsOff
		}
		hash, err := s.hash(c.password)
		u.PasswordHash = hash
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
	u.ID = cer.userID
	made, err := s.opts.Passkeys.FinishRegistration(*u, nil, cer.state, p.Credential)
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
func (s *Service) signedUp(ctx context.Context, u *domain.User, c *newAccount) (string, []string, error) {
	if c.passkey == nil {
		token, err := s.newSession(ctx, u.ID)
		return token, nil, err
	}
	c.made.UserID = u.ID
	p, err := s.repos.CreatePasskey(ctx, c.made)
	if errors.Is(err, domain.ErrConflict) {
		return "", nil, ErrPasskeyExists
	} else if err != nil {
		return "", nil, err
	}
	u.MFA = true
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyAdded, Email: u.Email, Detail: p.Name})
	codes, hashes := newRecoveryCodes()
	if _, err := s.repos.AddRecoveryCodes(ctx, u.ID, hashes); err != nil {
		return "", nil, err
	}
	token, err := s.newSessionWith(ctx, u.ID, []string{p.AMR(), amrMFA})
	return token, codes, err
}
