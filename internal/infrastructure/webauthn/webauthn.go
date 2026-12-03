// Package webauthn runs passkey ceremonies with go-webauthn.
package webauthn

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/kipit-labs/kipitid/accounts"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Passkeys is the relying party: kipitid at its public URL. Passkeys are bound to its host name, so one made at
// id.example.com only signs in there.
type Passkeys struct {
	w *webauthn.WebAuthn
}

var _ domain.WebAuthn = (*Passkeys)(nil)

// New is the relying party of appURL (KIPITID_APP_URL). It fails for a host passkeys can't be bound to, such as an
// IP address.
func New(appURL string) (*Passkeys, error) {
	u, err := url.Parse(appURL)
	if err != nil {
		return nil, err
	}
	w, err := webauthn.New(&webauthn.Config{
		RPID: u.Hostname(), RPDisplayName: "kipitid", RPOrigins: []string{u.Scheme + "://" + u.Host},
	})
	if err != nil {
		return nil, fmt.Errorf("passkeys need KIPITID_APP_URL at a domain name (or localhost): %w", err)
	}
	return &Passkeys{w: w}, nil
}

// user adapts an account and its passkeys to the library.
type user struct {
	id, name, display string
	creds             []webauthn.Credential
}

func (u user) WebAuthnID() []byte                         { return []byte(u.id) }
func (u user) WebAuthnName() string                       { return u.name }
func (u user) WebAuthnDisplayName() string                { return u.display }
func (u user) WebAuthnCredentials() []webauthn.Credential { return u.creds }

func newUser(id string, ps []domain.Passkey) (user, error) {
	u := user{id: id}
	for _, p := range ps {
		var c webauthn.Credential
		if err := json.Unmarshal(p.Credential, &c); err != nil {
			return user{}, fmt.Errorf("passkey %s: %w", p.ID, err)
		}
		u.creds = append(u.creds, c)
	}
	return u, nil
}

func credentialID(id []byte) string { return base64.RawURLEncoding.EncodeToString(id) }

// The device must check who holds it (PIN, fingerprint, face): a passkey is then a second factor on its own.
var verified = protocol.VerificationRequired

func (p *Passkeys) BeginRegistration(du accounts.Account, existing []domain.Passkey) (json.RawMessage, []byte, error) {
	u, err := newUser(du.ID, existing)
	if err != nil {
		return nil, nil, err
	}
	u.name, u.display = du.Email, du.Name
	if u.display == "" {
		u.display = du.Email
	}
	options, session, err := p.w.BeginRegistration(u,
		webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
			RequireResidentKey: protocol.ResidentKeyRequired(), // discoverable: it signs in without an email
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			UserVerification:   verified,
		}),
		webauthn.WithExclusions(webauthn.Credentials(u.creds).CredentialDescriptors()),
	)
	return ceremony(options, session, err)
}

func (p *Passkeys) FinishRegistration(du accounts.Account, existing []domain.Passkey, state, response []byte) (domain.Passkey, error) {
	var session webauthn.SessionData
	if err := json.Unmarshal(state, &session); err != nil {
		return domain.Passkey{}, err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return domain.Passkey{}, fmt.Errorf("%w: %w", domain.ErrInvalid, err)
	}
	u, err := newUser(du.ID, existing)
	if err != nil {
		return domain.Passkey{}, err
	}
	cred, err := p.w.CreateCredential(u, session, parsed)
	if err != nil {
		return domain.Passkey{}, fmt.Errorf("%w: %w", domain.ErrInvalid, err)
	}
	record, err := json.Marshal(cred)
	return domain.Passkey{UserID: du.ID, CredentialID: credentialID(cred.ID), Credential: record, Synced: cred.Flags.BackupEligible}, err
}

func (p *Passkeys) BeginLogin(userID string, passkeys []domain.Passkey) (json.RawMessage, []byte, error) {
	if userID == "" {
		return ceremony(p.w.BeginDiscoverableLogin(webauthn.WithUserVerification(verified)))
	}
	u, err := newUser(userID, passkeys)
	if err != nil {
		return nil, nil, err
	}
	return ceremony(p.w.BeginLogin(u, webauthn.WithUserVerification(verified)))
}

func (p *Passkeys) FinishLogin(state, response []byte, find func(credentialID, userID string) ([]domain.Passkey, error)) (domain.Passkey, error) {
	var session webauthn.SessionData
	if err := json.Unmarshal(state, &session); err != nil {
		return domain.Passkey{}, err
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return domain.Passkey{}, fmt.Errorf("%w: %w", domain.ErrInvalid, err)
	}
	var stored []domain.Passkey
	lookup := func(rawID, userHandle []byte) (webauthn.User, error) {
		if stored, err = find(credentialID(rawID), string(userHandle)); err != nil {
			return nil, err
		}
		return newUser(string(userHandle), stored)
	}
	var cred *webauthn.Credential
	if len(session.UserID) == 0 {
		_, cred, err = p.w.ValidatePasskeyLogin(lookup, session, parsed)
	} else {
		var u webauthn.User
		if u, err = lookup(parsed.RawID, session.UserID); err == nil {
			cred, err = p.w.ValidateLogin(u, session, parsed)
		}
	}
	if err != nil {
		return domain.Passkey{}, fmt.Errorf("%w: %w", domain.ErrInvalid, err)
	}
	for _, s := range stored {
		if s.CredentialID != credentialID(cred.ID) {
			continue
		}
		// The library flags it without failing.
		if cred.Authenticator.CloneWarning {
			return s, domain.ErrPasskeyCloned
		}
		s.Credential, err = json.Marshal(cred)
		return s, err
	}
	return domain.Passkey{}, errors.New("the passkey that signed is not the account's")
}

// ceremony is what a Begin returns: the browser's options and the session to keep, as JSON.
func ceremony[T any](options T, session *webauthn.SessionData, err error) (json.RawMessage, []byte, error) {
	if err != nil {
		return nil, nil, err
	}
	o, err := json.Marshal(options)
	if err != nil {
		return nil, nil, err
	}
	s, err := json.Marshal(session)
	return o, s, err
}
