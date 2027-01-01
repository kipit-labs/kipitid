package accounts

import (
	"encoding/json"
	"time"
)

// The JSON the account routes send and receive, its consts, the limits the UI shows and the error codes, and nothing
// else: the UI (@kipit-labs/accounts) generates its TypeScript types from this file and accountshttp's wire.go.

// Account is the part of an app's user the module reads and writes; the app's user type embeds it.
type Account struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	// EmailVerifiedAt is when the email was shown to reach its owner (an emailed invite or sign-up link); nil while
	// unverified.
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	Name            string     `json:"name"`
	// Username is the name the account picked to be known by, lower case, "" until then; its for good once taken
	// (UserRepo.SetUsername). Always "" without Options.Usernames.
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"-"`
	// Groups the account belongs to, sorted; GroupAdmin makes it an admin.
	Groups []string `json:"groups"`
	// Language is "en", "fr", or "" until picked: the emails are in it.
	Language string `json:"language"`
	// BannedAt is set while the account may not sign in; BanReason tells them why.
	BannedAt  *time.Time `json:"bannedAt,omitempty"`
	BanReason string     `json:"banReason,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	// TOTPSecret is the authenticator app's key, sealed (Secrets, base64), "" while TOTP is off.
	TOTPSecret string `json:"-"`
	// MFA is whether the account has a second factor: TOTP or a passkey. Read only: the store fills it in from
	// TOTPSecret and the passkeys.
	MFA bool `json:"mfa"`
	// AtProvider is whether the account signs in at the home provider alone: its second factor is there, whatever MFA
	// says. Read only, set by Service.Users alone.
	AtProvider bool `json:"atProvider,omitempty"`
	// BannedAtProvider is whether kipitid banned the person (Kipitid.Synced), which only kipitid lifts; BannedAt stays the
	// app's own ban. Read only, set by Service.Users alone: nobody but an admin learns of it.
	BannedAtProvider bool `json:"bannedAtProvider,omitempty"`
	// Pending is whether the account has no way in yet: an admin hands its owner a link (PasswordLink), after the app
	// left kipitid. Read only, set by Service.Users alone.
	Pending bool `json:"pending,omitempty"`
	// LastSignInAt is when the account last signed in (SignInKinds in the audit log), nil if never. Read only, set by
	// ListUsers alone.
	LastSignInAt *time.Time `json:"lastSignInAt,omitempty"`
	// LinkOwed is an account of the home provider's whose friendships kipitid hasn't taken yet (Kipitid.Linked): no
	// session of it starts with kipitid connected until it did.
	LinkOwed bool `json:"-"`
}

// Session is a signed-in browser. Only a hash of its token is stored; ID names it to its owner and grants nothing.
type Session struct {
	ID        string `json:"id"`
	TokenHash string `json:"-"`
	UserID    string `json:"-"`
	// UserAgent and IP are the client's: IP follows it as the session is used.
	UserAgent  string    `json:"userAgent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	// AMR is how it signed in, as OpenID Connect's amr values (RFC 8176): "pwd", "otp", "hwk"/"swk" (a passkey),
	// "mfa" once a second factor passed. MFAAt is when one last did, at sign-in or since (a step-up); nil for none.
	AMR   []string   `json:"-"`
	MFAAt *time.Time `json:"-"`
	// ConfirmedAt is when its account, having no password, last proved it's them another way (the app's: a sign-in
	// again at a provider); it stands in for the password for ConfirmWindow.
	ConfirmedAt *time.Time `json:"-"`
	// IDToken and SID are the home provider's, for a session signed in there: signing out sends the ID token back,
	// and a sign-out of that SID there ends this session. Admin is whether the account was admin at this sign-in, as the provider
	// said or as one of the app's own: such an account is admin only in the sessions that say so. Empty for any other
	// session.
	IDToken string `json:"-"`
	SID     string `json:"-"`
	Admin   bool   `json:"-"`
}

type Invite struct {
	ID        string     `json:"id"`
	TokenHash string     `json:"-"`
	Email     string     `json:"email"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	// Emailed is whether the link went out by email: accepting it then verifies the email.
	Emailed bool `json:"emailed"`
}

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

// AuditKind names a security event. The app adds its own kinds (Options.AuditKinds).
type AuditKind string

const (
	AuditSetup           AuditKind = "setup"
	AuditSignIn          AuditKind = "sign_in"
	AuditSignInFailed    AuditKind = "sign_in_failed"
	AuditPasswordChanged AuditKind = "password_changed"
	AuditPasswordReset   AuditKind = "password_reset"
	AuditPasswordLink    AuditKind = "password_link"
	AuditBanned          AuditKind = "banned"
	AuditUnbanned        AuditKind = "unbanned"
	AuditGroupAdded      AuditKind = "group_added"
	AuditGroupRemoved    AuditKind = "group_removed"
	AuditAccountDeleted  AuditKind = "account_deleted"
	// AuditLocked is a sign-in or password check refused by a lock, the right password or not.
	AuditLocked AuditKind = "locked"
	// AuditPasswordCheckFailed is a wrong current password, to change the password or delete the account.
	AuditPasswordCheckFailed  AuditKind = "password_check_failed"
	AuditRegistered           AuditKind = "registered"
	AuditInviteCreated        AuditKind = "invite_created"
	AuditInviteDeleted        AuditKind = "invite_deleted"
	AuditInviteAccepted       AuditKind = "invite_accepted"
	AuditSessionRevoked       AuditKind = "session_revoked"
	AuditOtherSessionsRevoked AuditKind = "other_sessions_revoked"
	// AuditSessionsRevoked is an account signed out everywhere by an admin (Actor), without a ban.
	AuditSessionsRevoked  AuditKind = "sessions_revoked"
	AuditTOTPEnabled      AuditKind = "totp_enabled"
	AuditTOTPDisabled     AuditKind = "totp_disabled"
	AuditRecoveryCodeUsed AuditKind = "recovery_code_used"
	AuditPasskeyAdded     AuditKind = "passkey_added"
	AuditPasskeyRemoved   AuditKind = "passkey_removed"
	// AuditMFAFailed is a wrong code or a refused passkey as a second factor: at sign-in, step-up or to turn TOTP off.
	AuditMFAFailed AuditKind = "mfa_failed"
	// AuditStepUp is a second factor passed again by a signed-in session, as admin actions need one within minutes.
	AuditStepUp AuditKind = "step_up"
	// AuditPasskeyCloned is a passkey whose signature counter didn't move forward: two devices hold it. Refused.
	AuditPasskeyCloned AuditKind = "passkey_cloned"
	// AuditSignInPending is a first factor passed, waiting for the second: detail "reset" for a reset link, or the
	// first factor's amr when it isn't the password.
	AuditSignInPending  AuditKind = "sign_in_pending"
	AuditPasskeyRenamed AuditKind = "passkey_renamed" // detail: the new name
	// AuditInviteOpened is an invite link opened: its page asked which email the invite is for.
	AuditInviteOpened AuditKind = "invite_opened"
	// The account took a username; detail: the old one → the new one.
	AuditUsernameChanged AuditKind = "username_changed"
	// The account's email changed (Email is the new one); detail: the old one → the new one.
	AuditEmailChanged AuditKind = "email_changed"
	// The app left its home provider, kipitid (Detail), keeping its people; Email is the admin named.
	AuditLeftKipitid AuditKind = "left_kipitid"
	// AuditPasskeyRecovered is a passkey added with a reset link, by whoever lost theirs; detail: its name.
	AuditPasskeyRecovered AuditKind = "passkey_recovered"
	// AuditRecoveryLink is a recovery link sent by an admin (Actor) or printed on the server (detail: the command);
	// AuditSecondFactorsRemoved is one used: the account's passkeys, authenticator app and recovery codes are gone.
	AuditRecoveryLink         AuditKind = "recovery_link"
	AuditSecondFactorsRemoved AuditKind = "second_factors_removed"
	// AuditExternalLinked and AuditExternalUnlinked are an identity linked to an account or unlinked (detail: the
	// provider); AuditExternalRefused is a sign-in through one refused (detail: "<provider>: <code>").
	AuditExternalLinked   AuditKind = "external_linked"
	AuditExternalUnlinked AuditKind = "external_unlinked"
	AuditExternalRefused  AuditKind = "external_refused"
	// AuditAgentConnected and AuditAgentDisconnected are an AI agent its person let in, or out (detail: its name and
	// host); AuditAgentTokenReused is one disconnected because a refresh token of its came back: it was copied.
	AuditAgentConnected    AuditKind = "agent_connected"
	AuditAgentDisconnected AuditKind = "agent_disconnected"
	AuditAgentTokenReused  AuditKind = "agent_token_reused"
)

// AuditEvent is one security event. Emails are copied in, so the log outlives the accounts.
type AuditEvent struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	Kind AuditKind `json:"kind"`
	// Email is whose account it is about (as typed, for a failed sign-in); Actor the admin's who did it, if not them.
	Email string `json:"email"`
	Actor string `json:"actor,omitempty"`
	IP    string `json:"ip"`
	// Net is NetOf(IP), what the sign-in lock counts by.
	Net       string `json:"-"`
	UserAgent string `json:"userAgent"`
	// Detail is the ban reason, the group, a passkey's name, or how a sign-in went (its amr values).
	Detail string `json:"detail,omitempty"`
}

// ExternalIdentity is a person at a provider, (Issuer, Subject), linked to an account. It outlives its provider: the
// same issuer added again finds it.
type ExternalIdentity struct {
	ID      string `json:"id"`
	UserID  string `json:"-"`
	Issuer  string `json:"issuer"`
	Subject string `json:"-"`
	// Email is what the provider last said, for the person to tell their identities apart; never trusted.
	Email      string     `json:"email"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// IdentityView is a linked identity as its owner sees it: Provider is its provider's name, or the issuer once the
// provider is removed. ProviderID is the provider to confirm at: none once removed, or with sign-in off.
type IdentityView struct {
	ExternalIdentity `tstype:",extends"`
	Provider         string `json:"provider"`
	ProviderID       string `json:"providerId,omitempty"`
}

// Identities are the ways the account signs in besides passkeys: a password or not, and its linked identities.
type Identities struct {
	Password   bool           `json:"password"`
	Identities []IdentityView `json:"identities"`
}

// InviteLink is a new invite with the link to hand to the person; the link can't be shown again (only its hash is
// stored). EmailSent is whether it was also emailed.
type InviteLink struct {
	Invite    `tstype:",extends"`
	Link      string `json:"link"`
	EmailSent bool   `json:"emailSent"`
}

// ExternalStart is where to send the browser; State goes in its cookie.
type ExternalStart struct {
	URL   string `json:"url"`
	State string `json:"-"`
}

// Proof is a second factor: a Code (the authenticator app's, or a recovery code), or a passkey's answer (Credential)
// to the ceremony started for it.
type Proof struct {
	Code       string          `json:"code,omitempty"`
	Ceremony   string          `json:"ceremony,omitempty"`
	Credential json.RawMessage `json:"credential,omitempty"`
	// Device is the browser's device cookie (DeviceToken), set by the server, never the body: a known device passes
	// the account-wide lock.
	Device string `json:"-"`
}

// Ceremony starts one in the browser: Options go to navigator.credentials, its answer comes back with the ID.
type Ceremony struct {
	ID      string          `json:"ceremony"`
	Options json.RawMessage `json:"options"`
}

// NewPasskey is a passkey just added, with the recovery codes it brought: shown this once, when the account had none.
type NewPasskey struct {
	Passkey       `tstype:",extends"`
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

// PasskeyAnswer is the passkey the browser made for a NewAccountOptions ceremony, and its name.
type PasskeyAnswer struct {
	Ceremony   string          `json:"ceremony"`
	Name       string          `json:"passkeyName"`
	Credential json.RawMessage `json:"credential"`
}

// RecoveryStart starts adding a passkey with a reset link; Code is whether the account's second factor must pass too
// (a code from the authenticator app or a recovery code).
type RecoveryStart struct {
	Ceremony `tstype:",extends"`
	Code     bool `json:"code"`
	// Email is whether the account has none yet: the person gives one with the passkey.
	Email bool `json:"email,omitempty"`
}

// SessionView is a session as its owner sees it.
type SessionView struct {
	Session `tstype:",extends"`
	// Current is the session the list was asked from.
	Current bool `json:"current"`
}

// Agent is an AI agent (an MCP client) the account let in: what it may do (Scopes), until it goes unused too long.
type Agent struct {
	ID     string `json:"id"`
	UserID string `json:"-"`
	// ClientID is the URL of the client's metadata document, Host its host: the one thing about it that is proven.
	// Name is what the document says.
	ClientID   string     `json:"-"`
	Name       string     `json:"name"`
	Host       string     `json:"host"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
	ExpiresAt  time.Time  `json:"expiresAt"`
}

// AgentRequest is a client's authorization request, as its query names each parameter.
type AgentRequest struct {
	ResponseType        string `json:"response_type"`
	ClientID            string `json:"client_id"`
	RedirectURI         string `json:"redirect_uri"`
	State               string `json:"state"`
	Scope               string `json:"scope"`
	Resource            string `json:"resource"`
	CodeChallenge       string `json:"code_challenge"`
	CodeChallengeMethod string `json:"code_challenge_method"`
}

// AgentConsent is an AgentRequest as the consent page shows it. The answer goes to RedirectHost: Local when that is
// the person's own computer.
type AgentConsent struct {
	Name         string   `json:"name"`
	Host         string   `json:"host"`
	RedirectHost string   `json:"redirectHost"`
	Local        bool     `json:"local"`
	Scopes       []string `json:"scopes"`
}

// MFAState is the signed-in account's second factors.
type MFAState struct {
	TOTP bool `json:"totp"`
	// RecoveryCodes is how many unused recovery codes are left.
	RecoveryCodes int       `json:"recoveryCodes"`
	Passkeys      []Passkey `json:"passkeys"`
}

type TOTPSetup struct {
	Secret string `json:"secret"`
	// URI is the otpauth:// link the QR code holds.
	URI string `json:"uri"`
}

// State is what the sign-in pages need to know, and who is signed in, if anyone. It goes to the browser whole, User
// with every field of the app's U, as U goes to its owner (/api/me) and to admins (the users list): a field the app
// must keep private needs `json:"-"`, as Account's password hash and TOTP secret have. accountstest.NoSecrets checks
// it in the app's tests.
type State[U any] struct {
	SetupRequired bool `json:"setupRequired"`
	// RegistrationOpen is whether the sign-up form takes new accounts.
	RegistrationOpen bool `json:"registrationOpen"`
	// EmailEnabled is whether the server sends email: without, people ask an admin for reset links.
	EmailEnabled bool `json:"emailEnabled"`
	// Passkeys is whether passkeys work here; PasswordsOff whether only they do.
	Passkeys     bool `json:"passkeys"`
	PasswordsOff bool `json:"passwordsOff,omitempty"`
	// LocalOff is whether the home provider is the only way in (Options.LocalOff).
	LocalOff bool `json:"localOff,omitempty"`
	User     *U   `json:"user,omitempty"`
	// AtProvider is whether the signed-in account signs in at the home provider alone: its password and second
	// factors are there, and the module refuses them here (ErrAtProvider).
	AtProvider bool `json:"atProvider,omitempty"`
	// AtKipitid is AtProvider with kipitid as the home provider: it keeps the account's name, language and friendships
	// too, for every app.
	AtKipitid bool `json:"atKipitid,omitempty"`
	// AdminAccess is why this session may not act as admin yet (AdminAccess's code: mfa_setup_required,
	// step_up_required, provider_mfa_required, reauth_required), for an admin; "" when it may, or for a member.
	AdminAccess string `json:"adminAccess,omitempty"`
	// AdminMFAOptional is whether admins need no second factor here (Options.AdminMFAOptional), told to admins only.
	AdminMFAOptional bool `json:"adminMfaOptional,omitempty"`
	// MFA lists how the sign-in waiting for its second step can finish (PendingMethods), when one is: the app fills
	// it in from the browser's cookie.
	MFA []string `json:"mfa,omitempty"`
}

// MinPassword is the shortest password, in characters.
const MinPassword = 10

// MaxPasswordBytes is the longest: bcrypt ignores the rest, so refuse rather than truncate.
const MaxPasswordBytes = 72

// MaxName is the longest name, in characters.
const MaxName = 80

// MaxBanReason is the longest ban reason, in characters.
const MaxBanReason = 500

// MaxPasskeyName is the longest passkey name, in characters.
const MaxPasskeyName = 60

// Codes of the errors the UI translates: each is an Error in Codes.
const (
	CodeSignedOut               = "signed_out"
	CodeInvalidCredentials      = "invalid_credentials"
	CodeAccountLocked           = "account_locked"
	CodeBanned                  = "banned"
	CodeWrongSetupToken         = "wrong_setup_token"
	CodeSetupDone               = "setup_done"
	CodeAdminOnly               = "admin_only"
	CodeInvalidEmail            = "invalid_email"
	CodeEmailTaken              = "email_taken"
	CodeRegistrationClosed      = "registration_closed"
	CodeInvalidInvite           = "invalid_invite"
	CodeInvalidSignup           = "invalid_signup"
	CodeInvalidReset            = "invalid_reset"
	CodeInvalidEmailChange      = "invalid_email_change"
	CodeEmailRequired           = "email_required"
	CodeEmailDisabled           = "email_disabled"
	CodeWrongPassword           = "wrong_password"
	CodeCurrentSession          = "current_session"
	CodeLastAdmin               = "last_admin"
	CodeNameTooLong             = "name_too_long"
	CodePasswordTooShort        = "password_too_short"
	CodePasswordTooLong         = "password_too_long"
	CodeBannedUser              = "banned_user"
	CodeSelf                    = "self"
	CodeAdminUser               = "admin_user"
	CodeReasonRequired          = "reason_required"
	CodeReasonTooLong           = "reason_too_long"
	CodeUsernameTaken           = "username_taken"
	CodeUsernamesOff            = "usernames_off"
	CodeUnknownGroup            = "unknown_group"
	CodeInvalidUsername         = "invalid_username"
	CodeUsernameReserved        = "username_reserved"
	CodeInvalidFilter           = "invalid_filter"
	CodePasswordsOff            = "passwords_off"
	CodeConfirmRequired         = "confirm_required"
	CodeMfaSetupRequired        = "mfa_setup_required"
	CodeStepUpRequired          = "step_up_required"
	CodeWrongCode               = "wrong_code"
	CodeCodeUsed                = "code_used"
	CodeMfaLocked               = "mfa_locked"
	CodeTotpOn                  = "totp_on"
	CodeTotpOff                 = "totp_off"
	CodeTotpSetupExpired        = "totp_setup_expired"
	CodeTotpNeedsKey            = "totp_needs_key"
	CodeSignInExpired           = "sign_in_expired"
	CodeMfaUnavailable          = "mfa_unavailable"
	CodePasskeysOff             = "passkeys_off"
	CodePasskeyRefused          = "passkey_refused"
	CodePasskeyExists           = "passkey_exists"
	CodeNoPasskey               = "no_passkey"
	CodePasskeyName             = "passkey_name"
	CodeRecoveryNeedsAdmin      = "recovery_needs_admin"
	CodeRecoveryNeedsEmail      = "recovery_needs_email"
	CodeExternalExpired         = "external_expired"
	CodeProviderRefused         = "provider_refused"
	CodeProviderUnavailable     = "provider_unavailable"
	CodeProviderSignInOff       = "provider_sign_in_off"
	CodeExternalNotLinked       = "external_not_linked"
	CodeExternalUnverified      = "external_unverified"
	CodeExternalDomain          = "external_domain"
	CodeExternalEmailTaken      = "external_email_taken"
	CodeExternalLinkedElsewhere = "external_linked_elsewhere"
	CodeExternalNotFresh        = "external_not_fresh"
	CodeExternalNotYours        = "external_not_yours"
	CodeLastSignIn              = "last_sign_in"
	CodeLocalLoginOff           = "local_login_off"
	CodeOidcEmailMissing        = "oidc_email_missing"
	CodeOidcEmailTaken          = "oidc_email_taken"
	CodeLinkRequired            = "link_required"
	CodePassSecondFactor        = "pass_second_factor"
	CodeLinkExpired             = "link_expired"
	CodeSignInRevoked           = "sign_in_revoked"
	CodeAtProvider              = "at_provider"
	CodeReauthRequired          = "reauth_required"
	CodeProviderMfaRequired     = "provider_mfa_required"
	CodeAgentRequest            = "agent_request"
	CodeAgentClient             = "agent_client"
)
