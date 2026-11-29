package domain

import (
	"encoding/json"
	"time"
)

// Passkey is a WebAuthn credential: a key on a device or in a password manager that signs the person in.
type Passkey struct {
	ID     string `json:"id"`
	UserID string `json:"-"`
	Name   string `json:"name"`
	// CredentialID is the authenticator's name for the key (base64url); Credential the record the WebAuthn library
	// keeps about it (public key, counter, flags), opaque here.
	CredentialID string `json:"-"`
	Credential   []byte `json:"-"`
	// Synced is a key the device may back up or sync (a password manager's, a phone's), which counts as a software key
	// ("swk"); others stay on their hardware ("hwk").
	Synced     bool       `json:"synced"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// AMR is the amr value (RFC 8176) a sign-in with p adds.
func (p Passkey) AMR() string {
	if p.Synced {
		return "swk"
	}
	return "hwk"
}

// WebAuthn runs the two halves of each passkey ceremony. Options go to the browser's navigator.credentials, its
// response comes back; state is what the server keeps in between.
type WebAuthn interface {
	// BeginRegistration asks for a new passkey for u, other than the ones u has.
	BeginRegistration(u User, existing []Passkey) (options json.RawMessage, state []byte, err error)
	// FinishRegistration checks the browser's response and returns the new passkey, unnamed and unsaved.
	FinishRegistration(u User, existing []Passkey, state, response []byte) (Passkey, error)
	// BeginLogin asks for one of passkeys, or for any passkey of this site (a discoverable sign-in) when there are none.
	BeginLogin(userID string, passkeys []Passkey) (options json.RawMessage, state []byte, err error)
	// FinishLogin checks the browser's assertion and returns the passkey that signed, its record updated. find returns
	// the passkeys of the account the browser says the key is for (userID).
	FinishLogin(state, response []byte, find func(credentialID, userID string) ([]Passkey, error)) (Passkey, error)
}
