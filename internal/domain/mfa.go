package domain

import "github.com/kipit-labs/kipitid/accounts"

// Second factors are the accounts module's; the WebAuthn library stays in infrastructure/webauthn behind WebAuthn.
type (
	Passkey       = accounts.Passkey
	MFARepository = accounts.MFARepo
	WebAuthn      = accounts.WebAuthn
)

// ErrPasskeyCloned is a passkey that signed with a counter no higher than the last: another device holds its key.
var ErrPasskeyCloned = accounts.ErrPasskeyCloned
