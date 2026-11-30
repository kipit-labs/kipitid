package domain

import (
	"context"
	"net/netip"
	"time"
)

// AuditKind names a security event.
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
	// AuditTokenRefused is an app's token request refused (wrong secret, code or verifier); Detail "<client>: <error>".
	AuditTokenRefused AuditKind = "token_refused"
	// AuditAppSignedOut is a sign-out from an app, which ends the kipitid session; Detail is the client.
	AuditAppSignedOut AuditKind = "app_signed_out"
	// AuditKeyRotated is a new token signing key; Detail is its id.
	AuditKeyRotated       AuditKind = "key_rotated"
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
	// AuditSignInPending is a right password (or reset link, detail "reset") waiting for its second factor.
	AuditSignInPending  AuditKind = "sign_in_pending"
	AuditPasskeyRenamed AuditKind = "passkey_renamed" // detail: the new name
	// External providers: added or removed, or sign-in through one turned off or on, by an admin (detail: its name); an identity at one linked to an account
	// or unlinked (detail: the provider); a sign-in through one refused (detail: "<provider>: <code>").
	AuditProviderAdded     AuditKind = "provider_added"
	AuditProviderRemoved   AuditKind = "provider_removed"
	AuditProviderSignInOff AuditKind = "provider_sign_in_off"
	AuditProviderSignInOn  AuditKind = "provider_sign_in_on"
	AuditExternalLinked    AuditKind = "external_linked"
	AuditExternalUnlinked  AuditKind = "external_unlinked"
	AuditExternalRefused   AuditKind = "external_refused"
	// A person let an app know what it asked (detail "<client>: <scopes>", ", skipped" when the app skips consent),
	// or took it back from their account page (detail: the client).
	AuditConsentGranted AuditKind = "consent_granted"
	AuditConsentRevoked AuditKind = "consent_revoked"
	// AuditInviteOpened is an invite link opened: its page asked which email the invite is for.
	AuditInviteOpened AuditKind = "invite_opened"
	// AuditAppRefused: a restricted app's sign-in refused to someone in none of its groups; detail: the app.
	AuditAppRefused AuditKind = "app_refused"
	// An admin made, changed, gave a new secret to or deleted an app in the admin panel; detail: the app, and what
	// changed.
	AuditClientCreated       AuditKind = "client_created"
	AuditClientUpdated       AuditKind = "client_updated"
	AuditClientSecretRotated AuditKind = "client_secret_rotated"
	AuditClientDeleted       AuditKind = "client_deleted"
	// AuditRefreshReused is a used refresh token coming back, copied: its family ended.
	AuditRefreshReused AuditKind = "refresh_reused"
	// The account took a username; detail: the old one → the new one.
	AuditUsernameChanged AuditKind = "username_changed"
	// AuditPasskeyRecovered is a passkey added with a reset link, by whoever lost theirs; detail: its name.
	AuditPasskeyRecovered AuditKind = "passkey_recovered"
	// AuditRecoveryLink is a recovery link sent by an admin (Actor) or printed on the server (detail: the command);
	// AuditSecondFactorsRemoved is one used: the account's passkeys, authenticator app and recovery codes are gone.
	AuditRecoveryLink         AuditKind = "recovery_link"
	AuditSecondFactorsRemoved AuditKind = "second_factors_removed"
	// AuditBrandingChanged is the instance's branding set by an admin; detail: its name and accents.
	AuditBrandingChanged AuditKind = "branding_changed"
)

// AuditKinds is every kind, for the test that each has a label.
var AuditKinds = []AuditKind{AuditSetup, AuditSignIn, AuditSignInFailed, AuditPasswordChanged, AuditPasswordReset,
	AuditPasswordLink, AuditBanned, AuditUnbanned, AuditGroupAdded, AuditGroupRemoved, AuditAccountDeleted, AuditLocked,
	AuditPasswordCheckFailed, AuditRegistered, AuditInviteCreated, AuditInviteDeleted, AuditInviteAccepted,
	AuditSessionRevoked, AuditOtherSessionsRevoked, AuditTokenRefused, AuditAppSignedOut, AuditKeyRotated,
	AuditTOTPEnabled, AuditTOTPDisabled, AuditRecoveryCodeUsed, AuditPasskeyAdded, AuditPasskeyRemoved, AuditMFAFailed,
	AuditStepUp, AuditPasskeyCloned, AuditSignInPending, AuditPasskeyRenamed, AuditProviderAdded, AuditProviderRemoved,
	AuditExternalLinked, AuditExternalUnlinked, AuditExternalRefused, AuditProviderSignInOff, AuditProviderSignInOn,
	AuditConsentGranted, AuditConsentRevoked, AuditInviteOpened, AuditAppRefused,
	AuditClientCreated, AuditClientUpdated, AuditClientSecretRotated, AuditClientDeleted, AuditRefreshReused, AuditUsernameChanged,
	AuditPasskeyRecovered, AuditRecoveryLink, AuditSecondFactorsRemoved, AuditBrandingChanged}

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
	// Detail is the ban reason, the group, a passkey's name, or how a sign-in went (its amr values, and the provider).
	Detail string `json:"detail,omitempty"`
}

// AuditFilter narrows the audit log; a zero field matches every event.
type AuditFilter struct {
	Kinds []AuditKind
	// Email and Actor match whatever their case; Net is NetOf an IP, so an IPv6 /64 is one source.
	Email, Actor, Net string
	// From and To bound At, both included.
	From, To time.Time
	// Q is text in the email, actor, detail, IP or user agent.
	Q string
}

// AuditRepository keeps the security events.
type AuditRepository interface {
	Record(ctx context.Context, e AuditEvent) error
	// ListAudit returns the newest events f matches, at most limit, older than before (an event ID, "" for the newest).
	ListAudit(ctx context.Context, f AuditFilter, before string, limit int) ([]AuditEvent, error)
	// Failures counts email's events of kind since since, from net only unless net is "", back to its last sign-in,
	// password reset or password change (back to its last sign-in only for AuditMFAFailed: a new password doesn't
	// clear wrong codes).
	Failures(ctx context.Context, kind AuditKind, email, net string, since time.Time) (int, error)
}

// NetOf is the network failures from ip count against: an IPv4 address itself, or an IPv6 address's /64, which one
// subscriber usually holds whole and can pick any address in.
func NetOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// Client is who makes a request, recorded on the sessions it starts and the events it causes.
type Client struct {
	UserAgent string
	IP        string
}

type clientKey struct{}

// WithClient attaches the requesting client to ctx.
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ClientFrom returns the client attached by WithClient, or a zero Client.
func ClientFrom(ctx context.Context) Client {
	c, _ := ctx.Value(clientKey{}).(Client)
	return c
}
