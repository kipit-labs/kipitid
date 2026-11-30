package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const maxPasskeyName = 60

var (
	ErrPasskeysOff    = domain.Coded(domain.ErrInvalid, "passkeys_off", "passkeys need kipitid at a domain name")
	ErrPasskeyRefused = domain.Coded(domain.ErrInvalid, "passkey_refused", "the passkey didn't work or took too long: try again")
	ErrPasskeyExists  = domain.Coded(domain.ErrConflict, "passkey_exists", "this passkey is already registered")
	ErrNoPasskey      = domain.Coded(domain.ErrInvalid, "no_passkey", "this account has no passkey")
	ErrPasskeyName    = domain.Coded(domain.ErrInvalid, "passkey_name", fmt.Sprintf("name the passkey, in at most %d characters", maxPasskeyName))
)

func init() { ErrPasskeyName.Params = map[string]any{"max": maxPasskeyName} }

// What a ceremony is for: adding a passkey, signing in with one alone, or passing one as a second factor.
const (
	purposeRegister = "register"
	purposeSignIn   = "sign-in"
	purposeMFA      = "mfa"
)

// ceremony is a passkey ceremony between its two requests; userID is "" for a sign-in with a passkey alone.
type ceremony struct {
	purpose, userID string
	state           []byte
}

// Ceremony starts one in the browser: Options go to navigator.credentials, its answer comes back with the ID.
type Ceremony struct {
	ID      string          `json:"ceremony"`
	Options json.RawMessage `json:"options"`
}

func (s *Service) begin(purpose, userID string, options json.RawMessage, state []byte, err error) (Ceremony, error) {
	if err != nil {
		return Ceremony{}, err
	}
	id := randomToken(16)
	s.ceremonies.put(id, ceremony{purpose: purpose, userID: userID, state: state}, s.now().Add(ceremonyTTL))
	return Ceremony{ID: id, Options: options}, nil
}

// PasskeyOptions starts adding a passkey, once the user gives their password (and, with a second factor, passed it
// lately).
func (s *Service) PasskeyOptions(ctx context.Context, me domain.User, sess domain.Session, password string) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, ErrPasskeysOff
	}
	if err := s.changeFactors(ctx, me, sess, &password); err != nil {
		return Ceremony{}, err
	}
	existing, err := s.repos.ListPasskeys(ctx, me.ID)
	if err != nil {
		return Ceremony{}, err
	}
	options, state, err := s.opts.Passkeys.BeginRegistration(me, existing)
	return s.begin(purposeRegister, me.ID, options, state, err)
}

// NewPasskey is a passkey just added, with the recovery codes it brought: shown this once, when the account had none.
type NewPasskey struct {
	domain.Passkey
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

// AddPasskey saves the passkey the browser made for the ceremony, under name. When it is the account's first factor,
// the session has just passed it. An account without recovery codes gets them, so a lost passkey can be got over.
func (s *Service) AddPasskey(ctx context.Context, me domain.User, sess domain.Session, ceremonyID, name string, response []byte) (NewPasskey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return NewPasskey{}, ErrPasskeyName
	}
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purposeRegister || c.userID != me.ID || s.opts.Passkeys == nil {
		return NewPasskey{}, ErrPasskeyRefused
	}
	existing, err := s.repos.ListPasskeys(ctx, me.ID)
	if err != nil {
		return NewPasskey{}, err
	}
	p, err := s.opts.Passkeys.FinishRegistration(me, existing, c.state, response)
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return NewPasskey{}, ErrPasskeyRefused
	}
	p.Name = name
	if p, err = s.repos.CreatePasskey(ctx, p); errors.Is(err, domain.ErrConflict) {
		return NewPasskey{}, ErrPasskeyExists
	} else if err != nil {
		return NewPasskey{}, err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyAdded, Email: me.Email, Detail: name})
	added := NewPasskey{Passkey: p}
	codes, hashes := newRecoveryCodes()
	if ok, err := s.repos.AddRecoveryCodes(ctx, me.ID, hashes); err != nil {
		return NewPasskey{}, err
	} else if ok {
		added.RecoveryCodes = codes
	}
	return added, s.enrolled(ctx, me, sess, p.AMR())
}

// RenamePasskey renames one of the user's passkeys, in a session that passed a second factor lately.
func (s *Service) RenamePasskey(ctx context.Context, me domain.User, sess domain.Session, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return ErrPasskeyName
	}
	if err := s.changeFactors(ctx, me, sess, nil); err != nil {
		return err
	}
	if err := s.repos.RenamePasskey(ctx, me.ID, id, name); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyRenamed, Email: me.Email, Detail: name})
	return nil
}

// DeletePasskey removes one of the user's passkeys, once they give their password in a session that passed a second
// factor lately.
func (s *Service) DeletePasskey(ctx context.Context, me domain.User, sess domain.Session, id, password string) error {
	if err := s.changeFactors(ctx, me, sess, &password); err != nil {
		return err
	}
	p, err := s.repos.DeletePasskey(ctx, me.ID, id)
	if err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyRemoved, Email: me.Email, Detail: p.Name})
	return nil
}

// SignInOptions starts a sign-in with a passkey alone: the browser offers the ones it holds for this site.
func (s *Service) SignInOptions() (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, ErrPasskeysOff
	}
	options, state, err := s.opts.Passkeys.BeginLogin("", nil)
	return s.begin(purposeSignIn, "", options, state, err)
}

// PasskeySignIn signs in with the passkey the browser answered the ceremony with. The device checked who holds it
// (PIN, fingerprint, face), so it is a second factor on its own: no password, no code.
func (s *Service) PasskeySignIn(ctx context.Context, ceremonyID string, response []byte) (domain.User, string, error) {
	var u domain.User
	p, err := s.finishLogin(ctx, ceremonyID, purposeSignIn, "", response, func(credentialID, userID string) ([]domain.Passkey, error) {
		p, err := s.repos.GetPasskeyByCredentialID(ctx, credentialID)
		if err != nil {
			return nil, err
		}
		if p.UserID != userID {
			return nil, domain.ErrNotFound
		}
		if u, err = s.repos.GetUser(ctx, userID); err != nil {
			return nil, err
		}
		return s.repos.ListPasskeys(ctx, userID)
	})
	if err != nil {
		if u.ID != "" {
			s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignInFailed, Email: u.Email, Detail: "passkey"})
		}
		return domain.User{}, "", err
	}
	if u.BannedAt != nil {
		return domain.User{}, "", banned(u.BanReason)
	}
	_ = s.repos.DeleteExpiredSessions(ctx)
	amr := []string{p.AMR(), amrMFA}
	token, err := s.newSessionWith(ctx, u.ID, amr)
	if err != nil {
		return domain.User{}, "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: u.Email, Detail: strings.Join(amr, " ")})
	return u, token, nil
}

// finishLogin checks a passkey's answer to the ceremony, which must be for purpose and userID, and stores its record
// as used. Any refusal is ErrPasskeyRefused; a storage failure while finding the passkey comes back as is.
func (s *Service) finishLogin(ctx context.Context, ceremonyID, purpose, userID string, response []byte,
	find func(credentialID, userID string) ([]domain.Passkey, error)) (domain.Passkey, error) {
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purpose || c.userID != userID || s.opts.Passkeys == nil {
		return domain.Passkey{}, ErrPasskeyRefused
	}
	// The library only says the lookup failed.
	var lookup error
	p, err := s.opts.Passkeys.FinishLogin(c.state, response, func(credentialID, userID string) ([]domain.Passkey, error) {
		ps, err := find(credentialID, userID)
		lookup = err
		return ps, err
	})
	if lookup != nil && !errors.Is(lookup, domain.ErrNotFound) {
		return domain.Passkey{}, lookup
	}
	if errors.Is(err, domain.ErrPasskeyCloned) {
		if u, err := s.repos.GetUser(ctx, p.UserID); err == nil {
			s.record(ctx, domain.AuditEvent{Kind: domain.AuditPasskeyCloned, Email: u.Email, Detail: p.Name})
		}
		return domain.Passkey{}, ErrPasskeyRefused
	}
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return domain.Passkey{}, ErrPasskeyRefused
	}
	return p, s.repos.PasskeyUsed(ctx, p.ID, p.Credential, s.now())
}

// mfaOptions starts a passkey ceremony for u's own passkeys, as a second factor.
func (s *Service) mfaOptions(ctx context.Context, u domain.User) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, ErrPasskeysOff
	}
	ps, err := s.repos.ListPasskeys(ctx, u.ID)
	if err != nil {
		return Ceremony{}, err
	}
	if len(ps) == 0 {
		return Ceremony{}, ErrNoPasskey
	}
	options, state, err := s.opts.Passkeys.BeginLogin(u.ID, ps)
	return s.begin(purposeMFA, u.ID, options, state, err)
}
