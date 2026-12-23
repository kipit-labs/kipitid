package accounts

import (
	"context"
	"encoding/json"
	"time"
)

// Repo is the storage the Service runs on, in the app's own tables. U is the app's user type, which embeds Account.
// Adapters return or wrap ErrNotFound and ErrConflict; accountstest.Run is what each must pass.
//
// The last-admin conditions (SetGroup, SetBan, DeleteUser) must hold under concurrent writes: one statement carrying
// the condition (UPDATE … WHERE (SELECT count(*) …) > 1), or a SERIALIZABLE transaction, or row locks on the admins
// (SELECT … FOR UPDATE). Under READ COMMITTED, Postgres' default, a count in one statement and the write in another
// let two admins removing each other both see two admins left, and both go. SQLite serializes its writes.
//
// The last admin is the last of the app's own: an admin the home provider made (IdentityRepo.SetProviderAdmin) may
// lose the group at their next sign-in there, so they don't keep one; the provider never takes an own admin's, so
// linking keeps them. Removing an admin
// of the app's own needs another of the app's own left; removing one of the provider's needs any other admin left.
//
// Every getter (GetUser, GetUserByEmail, ListUsers) fills every Account field the rules read, MFA included: a getter
// that drops one lets the path reading it skip a rule.
type Repo[U any] interface {
	UserRepo[U]
	SessionRepo
	InviteRepo[U]
	LinkRepo
	AuditRepo
	MFARepo
	IdentityRepo[U]
}

// UserRepo keeps accounts.
type UserRepo[U any] interface {
	CountUsers(ctx context.Context) (int, error)
	// CreateUser stores u with its groups, a new ID unless it has one, and CreatedAt; ErrConflict when the email is
	// taken, ErrUsernameTaken when its username is.
	CreateUser(ctx context.Context, u U) (U, error)
	// GetUser and GetUserByEmail (lower case) fill in Account.MFA.
	GetUser(ctx context.Context, id string) (U, error)
	GetUserByEmail(ctx context.Context, email string) (U, error)
	UpdatePassword(ctx context.Context, id, hash string) error
	// SetEmail changes the account's email (lower case), verified at verifiedAt (nil: not verified), and deletes its
	// reset links, sent to the old one, in the same transaction; ErrConflict, changing nothing, when another account
	// has the email.
	SetEmail(ctx context.Context, id, email string, verifiedAt *time.Time) error
	// ListUsers returns every account, by name, with its LastSignInAt.
	ListUsers(ctx context.Context) ([]U, error)
	// SetUsername sets the account's username; ErrUsernameTaken when another account has or ever had it, so a name
	// never passes from one person to another.
	SetUsername(ctx context.Context, id, name string) error
	// SetGroup adds the account to group, or removes it. ErrConflict, in the same write, for a banned account added to
	// a group or the last admin removed from GroupAdmin. Added to GroupAdmin, the account holds it of the app's own,
	// not through the provider.
	SetGroup(ctx context.Context, id, group string, member bool) error
	// SetBan bans the account (at set) or lifts the ban (nil); ErrConflict, in the same write, when banning an admin.
	SetBan(ctx context.Context, id string, at *time.Time, reason string) error
	// DeleteUser removes the account with its groups, sessions, invites and reset links; ErrConflict, in the same
	// write, for the last admin.
	DeleteUser(ctx context.Context, id string) error
}

// SessionRepo keeps signed-in browsers.
type SessionRepo interface {
	CreateSession(ctx context.Context, s Session) error
	// GetSession returns ErrNotFound for unknown or expired sessions.
	GetSession(ctx context.Context, tokenHash string) (Session, error)
	// TouchSession records that the session was used at from ip.
	TouchSession(ctx context.Context, tokenHash string, at time.Time, ip string) error
	// ListSessions returns the account's unexpired sessions, most recently used first.
	ListSessions(ctx context.Context, userID string) ([]Session, error)
	// DeleteSession ends a session on purpose (a sign-out).
	DeleteSession(ctx context.Context, tokenHash string) error
	// ExpireSession deletes a session that ran out (unused too long). The app may tell it from a sign-out.
	ExpireSession(ctx context.Context, tokenHash string) error
	// DeleteSessionByID deletes one of the account's sessions, or returns ErrNotFound.
	DeleteSessionByID(ctx context.Context, userID, id string) error
	// DeleteUserSessions deletes every session of the account but the one of keepTokenHash ("" for none), and in the
	// same write its connected agents, in an app keeping them (AgentRepo).
	DeleteUserSessions(ctx context.Context, userID, keepTokenHash string) error
	DeleteExpiredSessions(ctx context.Context) error
	// SetSessionMFA records that the session passed a second factor at at, and how it is signed in now.
	SetSessionMFA(ctx context.Context, tokenHash string, amr []string, at time.Time) error
}

// InviteRepo keeps the links to join.
type InviteRepo[U any] interface {
	// CreateInvite stores i with a new ID and CreatedAt.
	CreateInvite(ctx context.Context, i Invite) (Invite, error)
	// ListInvites returns the unused, unexpired invites, newest first.
	ListInvites(ctx context.Context) ([]Invite, error)
	// GetInvite returns the invite of tokenHash while AcceptInvite would take it: unused, unexpired, its maker still
	// an unbanned admin; ErrNotFound otherwise.
	GetInvite(ctx context.Context, tokenHash string) (Invite, error)
	// OpenInvite notes that the invite's page showed its email; true only the first time.
	OpenInvite(ctx context.Context, id string) (bool, error)
	// AcceptInvite marks the invite used and creates u with its email, no groups, verified when the invite was
	// emailed, in one transaction; ErrNotFound when GetInvite wouldn't find it, ErrConflict when the email has an
	// account, ErrUsernameTaken when the username is taken.
	AcceptInvite(ctx context.Context, tokenHash string, u U) (U, error)
	// MarkInviteEmailed records that the invite's link went out by email.
	MarkInviteEmailed(ctx context.Context, id string) error
	// DeleteInvite deletes the invite and returns it.
	DeleteInvite(ctx context.Context, id string) (Invite, error)
}

// LinkRepo keeps the links mailed to an address: password resets and sign-ups waiting for their email.
type LinkRepo interface {
	// ReplaceReset stores r, dropping the account's earlier one.
	ReplaceReset(ctx context.Context, r PasswordReset) error
	GetReset(ctx context.Context, userID string) (PasswordReset, error)
	// FindReset returns the unexpired reset of tokenHash, leaving it to ConsumeReset.
	FindReset(ctx context.Context, tokenHash string) (PasswordReset, error)
	// ConsumeReset deletes and returns the unexpired reset, so a link works once.
	ConsumeReset(ctx context.Context, tokenHash string) (PasswordReset, error)
	DeleteResets(ctx context.Context, userID string) error
	// ReplaceSignUp keeps s as its email's only sign-up, and forgets the expired ones.
	ReplaceSignUp(ctx context.Context, s SignUp) error
	// ConsumeSignUp deletes and returns the unexpired sign-up of the token, so a link works once: ErrNotFound
	// otherwise.
	ConsumeSignUp(ctx context.Context, tokenHash string) (SignUp, error)
}

// AuditRepo keeps the security events. The sign-in locks count from it.
type AuditRepo interface {
	Record(ctx context.Context, e AuditEvent) error
	// ListAudit returns the newest events f matches, at most limit, older than before (an event ID, "" for the newest).
	ListAudit(ctx context.Context, f AuditFilter, before string, limit int) ([]AuditEvent, error)
	// Failures counts email's events of kind since since, from net only unless net is "", back to its last sign-in,
	// password reset or password change (back to its last sign-in only for AuditMFAFailed: a new password doesn't
	// clear wrong codes).
	Failures(ctx context.Context, kind AuditKind, email, net string, since time.Time) (int, error)
	// PruneAudit deletes the events from before before, but the last of SignInKinds of each account there is (by its
	// email), which Account.LastSignInAt comes from.
	PruneAudit(ctx context.Context, before time.Time) error
}

// MFARepo keeps the second factors: TOTP, recovery codes and passkeys.
type MFARepo interface {
	// SetTOTP turns TOTP on with secret and the hashes of new recovery codes, replacing any, or off with "" and none:
	// the codes then stay while the account has a passkey.
	SetTOTP(ctx context.Context, userID, secret string, recoveryHashes []string) error
	// AddRecoveryCodes stores hashes as the account's recovery codes when it has none; false when it has some.
	AddRecoveryCodes(ctx context.Context, userID string, hashes []string) (bool, error)
	// RemoveSecondFactors removes the account's passkeys, authenticator app and recovery codes, all at once.
	RemoveSecondFactors(ctx context.Context, userID string) error
	// UseTOTPStep records the time step of a code just accepted; ErrConflict when it or a later one already was, so a
	// code signs in once.
	UseTOTPStep(ctx context.Context, userID string, step int64) error
	// UseRecoveryCode deletes the account's code of that hash, or returns ErrNotFound.
	UseRecoveryCode(ctx context.Context, userID, hash string) error
	CountRecoveryCodes(ctx context.Context, userID string) (int, error)
	// CreatePasskey stores p with a new ID and CreatedAt; ErrConflict when its credential is already registered.
	CreatePasskey(ctx context.Context, p Passkey) (Passkey, error)
	// ListPasskeys returns the account's passkeys, oldest first.
	ListPasskeys(ctx context.Context, userID string) ([]Passkey, error)
	GetPasskeyByCredentialID(ctx context.Context, credentialID string) (Passkey, error)
	RenamePasskey(ctx context.Context, userID, id, name string) error
	// DeletePasskey deletes one of the account's passkeys and returns it, or returns ErrNotFound. The recovery codes
	// go with it when the account is left with no second factor.
	DeletePasskey(ctx context.Context, userID, id string) (Passkey, error)
	// PasskeyUsed stores the passkey's record after a sign-in (its counter moved) and when it was.
	PasskeyUsed(ctx context.Context, id string, credential []byte, at time.Time) error
}

// Hasher hashes passwords for storage and checks them: bcrypt in the apps.
type Hasher interface {
	Hash(password string) (string, error)
	// Compare returns an error unless password is the one hash was made from.
	Compare(hash, password string) error
}

// Mailer sends a plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}

// Secrets seals what is stored but must stay secret (the TOTP secrets): age in the apps.
type Secrets interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}

// WebAuthn runs the two halves of each passkey ceremony. Options go to the browser's navigator.credentials, its
// response comes back; state is what the server keeps in between.
type WebAuthn interface {
	// BeginRegistration asks for a new passkey for a, other than the ones a has.
	BeginRegistration(a Account, existing []Passkey) (options json.RawMessage, state []byte, err error)
	// FinishRegistration checks the browser's response and returns the new passkey, unnamed and unsaved.
	FinishRegistration(a Account, existing []Passkey, state, response []byte) (Passkey, error)
	// BeginLogin asks for one of passkeys, or for any passkey of this site (a discoverable sign-in) when there are none.
	BeginLogin(userID string, passkeys []Passkey) (options json.RawMessage, state []byte, err error)
	// FinishLogin checks the browser's assertion and returns the passkey that signed, its record updated. find returns
	// the passkeys of the account the browser says the key is for (userID). A key another device may hold too fails
	// with ErrPasskeyCloned, and the passkey, its record as it was.
	FinishLogin(state, response []byte, find func(credentialID, userID string) ([]Passkey, error)) (Passkey, error)
}
