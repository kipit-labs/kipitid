package accounts

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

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

func (s *Service[U]) begin(purpose, userID string, options json.RawMessage, state []byte, err error) (Ceremony, error) {
	if err != nil {
		return Ceremony{}, err
	}
	id := randomToken(16)
	s.ceremonies.put(id, ceremony{purpose: purpose, userID: userID, state: state}, s.now().Add(ceremonyTTL))
	return Ceremony{ID: id, Options: options}, nil
}

// PasskeyOptions starts adding a passkey, once the account gives its password (and, with a second factor, passed it
// lately).
func (s *Service[U]) PasskeyOptions(ctx context.Context, me U, sess Session, password string) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, s.errPasskeysOff()
	}
	m := s.acct(&me)
	if err := s.notAtHome(ctx, m.ID); err != nil {
		return Ceremony{}, err
	}
	if err := s.changeFactors(ctx, m, sess, &password); err != nil {
		return Ceremony{}, err
	}
	existing, err := s.repo.ListPasskeys(ctx, m.ID)
	if err != nil {
		return Ceremony{}, err
	}
	options, state, err := s.opts.Passkeys.BeginRegistration(*m, existing)
	return s.begin(purposeRegister, m.ID, options, state, err)
}

// NewPasskey is a passkey just added, with the recovery codes it brought: shown this once, when the account had none.
type NewPasskey struct {
	Passkey
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

// AddPasskey saves the passkey the browser made for the ceremony, under name. When it is the account's first factor,
// the session has just passed it. An account without recovery codes gets them, so a lost passkey can be got over.
func (s *Service[U]) AddPasskey(ctx context.Context, me U, sess Session, ceremonyID, name string, response []byte) (NewPasskey, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return NewPasskey{}, ErrPasskeyName
	}
	m := s.acct(&me)
	if err := s.notAtHome(ctx, m.ID); err != nil {
		return NewPasskey{}, err
	}
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purposeRegister || c.userID != m.ID || s.opts.Passkeys == nil {
		return NewPasskey{}, ErrPasskeyRefused
	}
	existing, err := s.repo.ListPasskeys(ctx, m.ID)
	if err != nil {
		return NewPasskey{}, err
	}
	p, err := s.opts.Passkeys.FinishRegistration(*m, existing, c.state, response)
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return NewPasskey{}, ErrPasskeyRefused
	}
	p.Name = name
	if p, err = s.repo.CreatePasskey(ctx, p); errors.Is(err, ErrConflict) {
		return NewPasskey{}, ErrPasskeyExists
	} else if err != nil {
		return NewPasskey{}, err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasskeyAdded, Email: m.Email, Detail: name})
	added := NewPasskey{Passkey: p}
	codes, hashes := newRecoveryCodes()
	if ok, err := s.repo.AddRecoveryCodes(ctx, m.ID, hashes); err != nil {
		return NewPasskey{}, err
	} else if ok {
		added.RecoveryCodes = codes
	}
	return added, s.enrolled(ctx, m, sess, p.AMR())
}

// RenamePasskey renames one of the account's passkeys, in a session that passed a second factor lately.
func (s *Service[U]) RenamePasskey(ctx context.Context, me U, sess Session, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyName {
		return ErrPasskeyName
	}
	m := s.acct(&me)
	if err := s.changeFactors(ctx, m, sess, nil); err != nil {
		return err
	}
	if err := s.repo.RenamePasskey(ctx, m.ID, id, name); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasskeyRenamed, Email: m.Email, Detail: name})
	return nil
}

// DeletePasskey removes one of the account's passkeys, once they give their password in a session that passed a
// second factor lately.
func (s *Service[U]) DeletePasskey(ctx context.Context, me U, sess Session, id, password string) error {
	m := s.acct(&me)
	if err := s.changeFactors(ctx, m, sess, &password); err != nil {
		return err
	}
	p, err := s.repo.DeletePasskey(ctx, m.ID, id)
	if err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditPasskeyRemoved, Email: m.Email, Detail: p.Name})
	return nil
}

// SignInOptions starts a sign-in with a passkey alone: the browser offers the ones it holds for this site.
func (s *Service[U]) SignInOptions() (Ceremony, error) {
	if err := s.localOff(); err != nil {
		return Ceremony{}, err
	}
	if s.opts.Passkeys == nil {
		return Ceremony{}, s.errPasskeysOff()
	}
	options, state, err := s.opts.Passkeys.BeginLogin("", nil)
	return s.begin(purposeSignIn, "", options, state, err)
}

// PasskeySignIn signs in with the passkey the browser answered the ceremony with. The device checked who holds it
// (PIN, fingerprint, face), so it is a second factor on its own: no password, no code.
func (s *Service[U]) PasskeySignIn(ctx context.Context, ceremonyID string, response []byte) (U, string, error) {
	if err := s.wayIn(ctx); err != nil {
		var none U
		return none, "", err
	}
	var u, none U
	p, err := s.finishLogin(ctx, ceremonyID, purposeSignIn, "", response, func(credentialID, userID string) ([]Passkey, error) {
		p, err := s.repo.GetPasskeyByCredentialID(ctx, credentialID)
		if err != nil {
			return nil, err
		}
		if p.UserID != userID {
			return nil, ErrNotFound
		}
		if u, err = s.repo.GetUser(ctx, userID); err != nil {
			return nil, err
		}
		return s.repo.ListPasskeys(ctx, userID)
	})
	a := s.acct(&u)
	if err != nil {
		if a.ID != "" {
			s.Record(ctx, AuditEvent{Kind: AuditSignInFailed, Email: a.Email, Detail: "passkey"})
		}
		return none, "", err
	}
	if a.BannedAt != nil {
		return none, "", Banned(a.BanReason)
	}
	_ = s.repo.DeleteExpiredSessions(ctx)
	amr := []string{p.AMR(), amrMFA}
	token, err := s.startSession(ctx, a.ID, amr, s.now())
	if err != nil {
		return none, "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditSignIn, Email: a.Email, Detail: strings.Join(amr, " ")})
	return u, token, nil
}

// finishLogin checks a passkey's answer to the ceremony, which must be for purpose and userID, and stores its record
// as used. Any refusal is ErrPasskeyRefused; a storage failure while finding the passkey comes back as is.
func (s *Service[U]) finishLogin(ctx context.Context, ceremonyID, purpose, userID string, response []byte,
	find func(credentialID, userID string) ([]Passkey, error)) (Passkey, error) {
	c, _, ok := s.ceremonies.take(ceremonyID)
	if !ok || c.purpose != purpose || c.userID != userID || s.opts.Passkeys == nil {
		return Passkey{}, ErrPasskeyRefused
	}
	// The library only says the lookup failed.
	var lookup error
	p, err := s.opts.Passkeys.FinishLogin(c.state, response, func(credentialID, userID string) ([]Passkey, error) {
		ps, err := find(credentialID, userID)
		lookup = err
		return ps, err
	})
	if lookup != nil && !errors.Is(lookup, ErrNotFound) {
		return Passkey{}, lookup
	}
	if errors.Is(err, ErrPasskeyCloned) {
		if u, err := s.repo.GetUser(ctx, p.UserID); err == nil {
			s.Record(ctx, AuditEvent{Kind: AuditPasskeyCloned, Email: s.acct(&u).Email, Detail: p.Name})
		}
		return Passkey{}, ErrPasskeyRefused
	}
	if err != nil {
		s.log.Info("passkey refused", "err", err)
		return Passkey{}, ErrPasskeyRefused
	}
	return p, s.repo.PasskeyUsed(ctx, p.ID, p.Credential, s.now())
}

// mfaOptions starts a passkey ceremony for userID's own passkeys, as a second factor.
func (s *Service[U]) mfaOptions(ctx context.Context, userID string) (Ceremony, error) {
	if s.opts.Passkeys == nil {
		return Ceremony{}, s.errPasskeysOff()
	}
	ps, err := s.repo.ListPasskeys(ctx, userID)
	if err != nil {
		return Ceremony{}, err
	}
	if len(ps) == 0 {
		return Ceremony{}, ErrNoPasskey
	}
	options, state, err := s.opts.Passkeys.BeginLogin(userID, ps)
	return s.begin(purposeMFA, userID, options, state, err)
}
