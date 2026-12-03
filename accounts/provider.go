package accounts

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// Signing in at OpenID Connect providers: the outside ones an admin adds (Options.Providers, kipitid's Google or
// Authentik) and the app's own (Options.Home, kipitid for its apps). The protocol stays in the app (Federation, the
// client module): the module takes who a provider vouched for (Identity) and decides what it signs in, makes or links.

// ProviderPolicy is what a provider's sign-in does for someone no account is linked to.
type ProviderPolicy string

const (
	// ProviderLinkOnly refuses them (ErrExternalNotLinked): they need an account, which links the provider, or an
	// invite.
	ProviderLinkOnly ProviderPolicy = "link"
	// ProviderCreate makes them an account from the email the provider verified, of Domains when listed; never by
	// linking one that has the email (ErrExternalEmailTaken).
	ProviderCreate ProviderPolicy = "create"
	// ProviderHome is the app's own provider (kipitid): it makes the accounts, unverified emails and all, its groups
	// make the admins, and an account made here with the same email is handed over to it by its own password or
	// passkey (ErrLinkRequired, LinkHome).
	ProviderHome ProviderPolicy = "home"
)

// Provider is an OpenID Connect provider people sign in through, the app being its client.
type Provider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	// ClientSecret is sealed (Options.Secrets) and never leaves the server.
	ClientSecret []byte         `json:"-"`
	Policy       ProviderPolicy `json:"policy"`
	// Domains limit ProviderCreate to emails of these domains; none is any.
	Domains []string `json:"domains"`
	// SignInOff stops every sign-in through the provider; its identities stay linked.
	SignInOff bool      `json:"signInOff"`
	CreatedAt time.Time `json:"createdAt"`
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

// Identity is who a provider signed in, from the ID token the app verified (signature, issuer, audience, expiry,
// nonce): the module trusts nothing else of it.
type Identity struct {
	// Issuer is the provider's, when the app says it: one that isn't the provider's is refused.
	Issuer  string
	Subject string
	Email   string
	// EmailVerified is the provider's word: ProviderCreate trusts an email only with it.
	EmailVerified bool
	Name          string
	// Username is the provider's preferred_username, as it sent it: a new account takes it when it is a valid username
	// no one has.
	Username string
	// Admin is what the home provider's groups say: it makes the account admin, in the sessions it starts only.
	Admin bool
	// IDToken and SID are the home provider's ID token and session, kept on the session for signing out there and
	// being signed out from there.
	IDToken, SID string
	// AuthTime is when the person last proved who they are there (auth_time); zero when it didn't say.
	AuthTime time.Time
	// MFA is the home provider's word that a second factor passed (its amr holds "mfa", RFC 8176): the second factor
	// of its accounts, an admin's rights holding for AdminMFAWindow after AuthTime. Outside providers' is ignored.
	MFA bool
}

// Flow is one sign-in at a provider: what the authorization request carries and its response is checked against.
// Fresh asks the provider for the person's credentials again (prompt=login, max_age=0).
type Flow struct {
	State, Nonce, Verifier, RedirectURL string
	Fresh                               bool
}

// Federation is the protocol at the outside providers, in the app: the code flow (PKCE S256, state, nonce, iss checked
// per RFC 9207). Failures wrap ErrProviderRefused when the provider said no; any other is the provider unavailable.
type Federation interface {
	// AuthURL is where to send the browser to sign in at p.
	AuthURL(ctx context.Context, p Provider, f Flow) (string, error)
	// Finish checks the authorization response the browser came back with, redeems its code with secret (p's client
	// secret, opened) and verifies the ID token: signature, issuer, audience, expiry, nonce.
	Finish(ctx context.Context, p Provider, secret string, f Flow, response url.Values) (Identity, error)
}

// ProviderRepo keeps the outside providers an admin added (the app's own screens add and remove them).
type ProviderRepo interface {
	// ListProviders returns every provider, by name.
	ListProviders(ctx context.Context) ([]Provider, error)
	GetProvider(ctx context.Context, id string) (Provider, error)
}

// IdentityRepo keeps the identities linked to the accounts. A store of outside providers (kipitid's) refuses, in the
// write itself, an identity whose issuer no provider has (ErrProviderGone).
type IdentityRepo[U any] interface {
	// LinkIdentity stores i; ErrConflict when its (issuer, subject) is linked already.
	LinkIdentity(ctx context.Context, i ExternalIdentity) (ExternalIdentity, error)
	// LinkFirstIdentity is LinkIdentity for the account's first identity at i.Issuer: ErrConflict when it has one, in
	// the write itself, so two links of one account at once link one.
	LinkFirstIdentity(ctx context.Context, i ExternalIdentity) (ExternalIdentity, error)
	// LinkOwedIdentity is LinkFirstIdentity marking the account owing kipitid a link (Account.LinkOwed), in the same
	// write: an account linked to a home provider that isn't kipitid yet must not be one kipitid's sync widens later.
	LinkOwedIdentity(ctx context.Context, i ExternalIdentity) (ExternalIdentity, error)
	GetIdentity(ctx context.Context, issuer, subject string) (ExternalIdentity, error)
	// ListIdentities returns the account's identities, oldest first.
	ListIdentities(ctx context.Context, userID string) ([]ExternalIdentity, error)
	// IdentityUsed records a sign-in with the identity, and the email the provider gave.
	IdentityUsed(ctx context.Context, id, email string, at time.Time) error
	// UnlinkIdentity deletes one of the account's identities and returns it: ErrNotFound, or ErrConflict when it is
	// the account's last way to sign in (no password, passkey or identity at another provider).
	UnlinkIdentity(ctx context.Context, userID, id string) (ExternalIdentity, error)
	// CreateExternalUser creates u, with no password and no groups, and links i to it, at once; ErrConflict when the
	// email is taken or the identity linked, ErrUsernameTaken when the username is.
	CreateExternalUser(ctx context.Context, u U, i ExternalIdentity) (U, error)
	// AcceptExternalInvite is AcceptInvite linking i to the account, in the same transaction; ErrConflict when i is
	// linked.
	AcceptExternalInvite(ctx context.Context, tokenHash string, u U, i ExternalIdentity) (U, error)
	// JoinUser gives id, a person the home provider's sync made (no email), their email: on the app from now on.
	// ErrConflict when another account has the email or they joined already.
	JoinUser(ctx context.Context, id, email string) error
	// SetProviderAdmin puts the account in GroupAdmin or takes it out, as the home provider's groups say: no
	// last-admin condition, the provider decides. ErrNotFound without the account.
	SetProviderAdmin(ctx context.Context, id string, admin bool) error
	// SetSessionConfirmed records that the session's account, having no password, proved it's them at at by a fresh
	// sign-in at one of its providers (Session.ConfirmedAt).
	SetSessionConfirmed(ctx context.Context, tokenHash string, at time.Time) error
}

// ErrProviderGone is a store refusing an identity whose provider was removed meanwhile; nothing was written.
var ErrProviderGone = errors.New("the identity's provider was removed")

var (
	ErrExternalExpired         = Coded(ErrUnauthorized, "external_expired", "this sign-in expired or was started in another browser: start again")
	ErrProviderRefused         = Coded(ErrUnauthorized, "provider_refused", "the provider refused the sign-in")
	ErrProviderUnavailable     = Coded(ErrInvalid, "provider_unavailable", "the provider can't be reached: try again later")
	ErrProviderSignInOff       = Coded(ErrForbidden, "provider_sign_in_off", "sign-in through this provider is turned off")
	ErrExternalNotLinked       = Coded(ErrUnauthorized, "external_not_linked", "no account here is linked to this one: sign in another way and link it from your account, or ask for an invite")
	ErrExternalUnverified      = Coded(ErrForbidden, "external_unverified", "the provider didn't confirm this email: no account is made from it")
	ErrExternalDomain          = Coded(ErrForbidden, "external_domain", "accounts aren't made for this email's domain")
	ErrExternalEmailTaken      = Coded(ErrConflict, "external_email_taken", "an account uses this email: sign in to it, then link the provider from your account")
	ErrExternalLinkedElsewhere = Coded(ErrConflict, "external_linked_elsewhere", "this account at the provider is linked to another account here")
	ErrExternalNotFresh        = Coded(ErrUnauthorized, "external_not_fresh", "the provider didn't ask for your credentials again: sign out of it and retry")
	ErrExternalNotYours        = Coded(ErrForbidden, "external_not_yours", "that account at the provider isn't the one linked to yours")
	ErrLastSignIn              = Coded(ErrConflict, "last_sign_in", "it's how you sign in: set a password or link another first")
)

// The home provider's errors.
var (
	// ErrLocalLoginOff is a password, passkey, invite or reset with Options.LocalOff: the provider is the only way in.
	ErrLocalLoginOff = Coded(ErrForbidden, "local_login_off", "sign in with the provider: password sign-in is off here")
	// ErrHomeEmailMissing is a home sign-in without a subject or a valid email.
	ErrHomeEmailMissing = Coded(ErrInvalid, "oidc_email_missing", "the sign-in provider sent no valid email address")
	// ErrHomeEmailTaken is the email of an account the home provider signs in as someone else.
	ErrHomeEmailTaken = Coded(ErrConflict, "oidc_email_taken", "an account with this email already exists here")
	// ErrLinkRequired is a first home sign-in with the email of an account made here: the provider doesn't verify
	// emails, so the account is handed over only once its own password or passkey proves it the person's (LinkHome).
	ErrLinkRequired = Coded(ErrConflict, "link_required", "an account made here has this email: link it first")
	ErrLinkExpired  = Coded(ErrInvalid, "link_expired", "this sign-in can no longer be linked: sign in again")
	// ErrSignInRevoked is a home sign-in made before the provider signed the person out everywhere.
	ErrSignInRevoked = Coded(ErrUnauthorized, "sign_in_revoked", "this sign-in was ended at the provider: sign in again")
	// ErrAtProvider is a change to how an account the home provider signs in signs in, or to its admin: they are the
	// provider's.
	ErrAtProvider = Coded(ErrForbidden, "at_provider", "this account signs in at the provider: change it there")
	// ErrReauthRequired is a change an account the home provider signs in makes without a sign-in there within
	// ReauthWindow.
	ErrReauthRequired = Coded(ErrForbidden, "reauth_required", "sign in again at the provider first")
	// ErrProviderMFARequired is an admin of the home provider's signed in there without a second factor.
	ErrProviderMFARequired = Coded(ErrForbidden, "provider_mfa_required", "sign in at the provider with a second factor to use the admin pages")
)

const (
	// ExternalFlowTTL bounds the time spent at an outside provider.
	ExternalFlowTTL = 10 * time.Minute
	// externalFreshness is how long before a fresh sign-in started the provider's credentials may have been given
	// (clock skew between it and the app).
	externalFreshness = time.Minute
	// ReauthWindow is how long after the home provider checked who signed in an account without a password may make
	// the changes that take one (delete itself).
	ReauthWindow = 10 * time.Minute
	// amrExternal is a sign-in through a provider. RFC 8176 has no value for it; "ext" says it isn't one of the app's
	// own factors, and never counts as a second one.
	amrExternal = "ext"
)

// AuditExternalLinked and AuditExternalUnlinked are an identity linked to an account or unlinked (detail: the
// provider); AuditExternalRefused is a sign-in through one refused (detail: "<provider>: <code>").
const (
	AuditExternalLinked   AuditKind = "external_linked"
	AuditExternalUnlinked AuditKind = "external_unlinked"
	AuditExternalRefused  AuditKind = "external_refused"
)
