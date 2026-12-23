package domain

import "github.com/kipit-labs/kipitid/accounts"

// The security events. The accounts module's kinds are its own; kipitid adds its provider's and its admin pages'.
type (
	AuditKind   = accounts.AuditKind
	AuditEvent  = accounts.AuditEvent
	AuditFilter = accounts.AuditFilter
)

const (
	AuditSetup                = accounts.AuditSetup
	AuditSignIn               = accounts.AuditSignIn
	AuditSignInFailed         = accounts.AuditSignInFailed
	AuditPasswordChanged      = accounts.AuditPasswordChanged
	AuditPasswordReset        = accounts.AuditPasswordReset
	AuditPasswordLink         = accounts.AuditPasswordLink
	AuditBanned               = accounts.AuditBanned
	AuditUnbanned             = accounts.AuditUnbanned
	AuditGroupAdded           = accounts.AuditGroupAdded
	AuditGroupRemoved         = accounts.AuditGroupRemoved
	AuditAccountDeleted       = accounts.AuditAccountDeleted
	AuditLocked               = accounts.AuditLocked
	AuditPasswordCheckFailed  = accounts.AuditPasswordCheckFailed
	AuditRegistered           = accounts.AuditRegistered
	AuditInviteCreated        = accounts.AuditInviteCreated
	AuditInviteDeleted        = accounts.AuditInviteDeleted
	AuditInviteAccepted       = accounts.AuditInviteAccepted
	AuditSessionRevoked       = accounts.AuditSessionRevoked
	AuditOtherSessionsRevoked = accounts.AuditOtherSessionsRevoked
	AuditSessionsRevoked      = accounts.AuditSessionsRevoked
	AuditTOTPEnabled          = accounts.AuditTOTPEnabled
	AuditTOTPDisabled         = accounts.AuditTOTPDisabled
	AuditRecoveryCodeUsed     = accounts.AuditRecoveryCodeUsed
	AuditPasskeyAdded         = accounts.AuditPasskeyAdded
	AuditPasskeyRemoved       = accounts.AuditPasskeyRemoved
	AuditMFAFailed            = accounts.AuditMFAFailed
	AuditStepUp               = accounts.AuditStepUp
	AuditPasskeyCloned        = accounts.AuditPasskeyCloned
	AuditSignInPending        = accounts.AuditSignInPending
	AuditPasskeyRenamed       = accounts.AuditPasskeyRenamed
	AuditInviteOpened         = accounts.AuditInviteOpened
	AuditUsernameChanged      = accounts.AuditUsernameChanged
	AuditEmailChanged         = accounts.AuditEmailChanged
	AuditLeftKipitid          = accounts.AuditLeftKipitid
	AuditPasskeyRecovered     = accounts.AuditPasskeyRecovered
	AuditRecoveryLink         = accounts.AuditRecoveryLink
	AuditSecondFactorsRemoved = accounts.AuditSecondFactorsRemoved
	AuditExternalLinked       = accounts.AuditExternalLinked
	AuditExternalUnlinked     = accounts.AuditExternalUnlinked
	AuditExternalRefused      = accounts.AuditExternalRefused
	// AuditTokenRefused is an app's token request refused (wrong secret, code or verifier); Detail "<client>: <error>".
	AuditTokenRefused AuditKind = "token_refused"
	// AuditAppSignedOut is a sign-out from an app, which ends the kipitid session; Detail is the client.
	AuditAppSignedOut AuditKind = "app_signed_out"
	// AuditKeyRotated is a new token signing key; Detail is its id.
	AuditKeyRotated AuditKind = "key_rotated"
	// External providers: added or removed, or sign-in through one turned off or on, by an admin (detail: its name).
	AuditProviderAdded     AuditKind = "provider_added"
	AuditProviderRemoved   AuditKind = "provider_removed"
	AuditProviderSignInOff AuditKind = "provider_sign_in_off"
	AuditProviderSignInOn  AuditKind = "provider_sign_in_on"
	// A person let an app know what it asked (detail "<client>: <scopes>", ", skipped" when the app skips consent),
	// or took it back from their account page (detail: the client).
	AuditConsentGranted AuditKind = "consent_granted"
	AuditConsentRevoked AuditKind = "consent_revoked"
	// AuditAppRefused: a restricted app's sign-in refused to someone in none of its groups; detail: the app.
	AuditAppRefused AuditKind = "app_refused"
	// An admin made, changed, gave a new secret to or deleted an app in the admin panel; detail: the app, and what
	// changed.
	AuditClientCreated       AuditKind = "client_created"
	AuditClientUpdated       AuditKind = "client_updated"
	AuditClientSecretRotated AuditKind = "client_secret_rotated"
	AuditClientDeleted       AuditKind = "client_deleted"
	// An admin made or deleted a shared group; detail: its name.
	AuditGroupCreated AuditKind = "group_created"
	AuditGroupDeleted AuditKind = "group_deleted"
	// AuditProvisionRefused is a call to the provision API with a wrong or missing secret.
	AuditProvisionRefused AuditKind = "provision_refused"
	// AuditRefreshReused is a used refresh token coming back, copied: its family ended.
	AuditRefreshReused AuditKind = "refresh_reused"
	// AuditBrandingChanged is the instance's branding set by an admin; detail: its name and accents.
	AuditBrandingChanged AuditKind = "branding_changed"
	// AuditPictureRemoved is an admin removing someone's picture.
	AuditPictureRemoved AuditKind = "picture_removed"
)

// AuditKinds is every kind, for the test that each has a label.
var AuditKinds = []AuditKind{AuditSetup, AuditSignIn, AuditSignInFailed, AuditPasswordChanged, AuditPasswordReset,
	AuditPasswordLink, AuditBanned, AuditUnbanned, AuditGroupAdded, AuditGroupRemoved, AuditAccountDeleted, AuditLocked,
	AuditPasswordCheckFailed, AuditRegistered, AuditInviteCreated, AuditInviteDeleted, AuditInviteAccepted,
	AuditSessionRevoked, AuditOtherSessionsRevoked, AuditSessionsRevoked, AuditTokenRefused, AuditAppSignedOut, AuditKeyRotated,
	AuditTOTPEnabled, AuditTOTPDisabled, AuditRecoveryCodeUsed, AuditPasskeyAdded, AuditPasskeyRemoved, AuditMFAFailed,
	AuditStepUp, AuditPasskeyCloned, AuditSignInPending, AuditPasskeyRenamed, AuditProviderAdded, AuditProviderRemoved,
	AuditExternalLinked, AuditExternalUnlinked, AuditExternalRefused, AuditProviderSignInOff, AuditProviderSignInOn,
	AuditConsentGranted, AuditConsentRevoked, AuditInviteOpened, AuditAppRefused,
	AuditClientCreated, AuditClientUpdated, AuditClientSecretRotated, AuditClientDeleted, AuditGroupCreated, AuditGroupDeleted, AuditProvisionRefused, AuditRefreshReused, AuditUsernameChanged, AuditEmailChanged, AuditLeftKipitid,
	AuditPasskeyRecovered, AuditRecoveryLink, AuditSecondFactorsRemoved, AuditBrandingChanged, AuditPictureRemoved}

// AuditRepository keeps the security events.
type AuditRepository = accounts.AuditRepo

// The requesting client, recorded on the sessions it starts and the events it causes (the accounts module's).
type Client = accounts.Client

var (
	NetOf      = accounts.NetOf
	WithClient = accounts.WithClient
	ClientFrom = accounts.ClientFrom
)
