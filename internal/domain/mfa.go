package domain

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// ErrPasskeyCloned is a passkey that signed with a counter no higher than the last: another device holds its key.
var ErrPasskeyCloned = errors.New("the passkey's signature counter went back: it may be copied")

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

// MFARepository keeps the second factors: TOTP, recovery codes and passkeys.
type MFARepository interface {
	// SetTOTP turns TOTP on with secret and the hashes of new recovery codes, replacing any, or off with "" and none:
	// the codes then stay while the account has a passkey.
	SetTOTP(ctx context.Context, userID, secret string, recoveryHashes []string) error
	// AddRecoveryCodes stores hashes as the user's recovery codes when it has none; false when it has some.
	AddRecoveryCodes(ctx context.Context, userID string, hashes []string) (bool, error)
	// RemoveSecondFactors removes the user's passkeys, authenticator app and recovery codes, all at once.
	RemoveSecondFactors(ctx context.Context, userID string) error
	// UseTOTPStep records the time step of a code just accepted; ErrConflict when it or a later one already was, so a
	// code signs in once.
	UseTOTPStep(ctx context.Context, userID string, step int64) error
	// UseRecoveryCode deletes the user's code of that hash, or returns ErrNotFound.
	UseRecoveryCode(ctx context.Context, userID, hash string) error
	CountRecoveryCodes(ctx context.Context, userID string) (int, error)
	// CreatePasskey stores p; ErrConflict when its credential is already registered.
	CreatePasskey(ctx context.Context, p Passkey) (Passkey, error)
	// ListPasskeys returns the user's passkeys, oldest first.
	ListPasskeys(ctx context.Context, userID string) ([]Passkey, error)
	GetPasskeyByCredentialID(ctx context.Context, credentialID string) (Passkey, error)
	RenamePasskey(ctx context.Context, userID, id, name string) error
	// DeletePasskey deletes one of the user's passkeys and returns it, or returns ErrNotFound. The recovery codes go
	// with it when the account is left with no second factor.
	DeletePasskey(ctx context.Context, userID, id string) (Passkey, error)
	// PasskeyUsed stores the passkey's record after a sign-in (its counter moved) and when it was.
	PasskeyUsed(ctx context.Context, id string, credential []byte, at time.Time) error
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
	// the passkeys of the account the browser says the key is for (userID). A key another device may hold too fails
	// with ErrPasskeyCloned, and the passkey, its record as it was.
	FinishLogin(state, response []byte, find func(credentialID, userID string) ([]Passkey, error)) (Passkey, error)
}
