package domain

import (
	"context"
	"errors"
	"net/url"
	"time"
)

// ExternalPolicy is what a provider's sign-in does for someone no account is linked to.
type ExternalPolicy string

const (
	// ExternalLinkOnly refuses them: they need an account (and link the provider from it) or an invite.
	ExternalLinkOnly ExternalPolicy = "link"
	// ExternalCreate makes them an account from their verified email, optionally of listed domains only.
	ExternalCreate ExternalPolicy = "create"
)

// ExternalProvider is an OpenID Connect provider people sign in to kipitid through (Google, Authentik, Pocket ID…),
// kipitid being its client.
type ExternalProvider struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	// ClientSecret is sealed (Encryption) and never leaves the server.
	ClientSecret []byte         `json:"-"`
	Policy       ExternalPolicy `json:"policy"`
	// Domains limit ExternalCreate to emails of these domains; none is any.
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

// ExternalRepository keeps the providers and the identities linked through them.
type ExternalRepository interface {
	// CreateProvider stores p; ErrConflict when its issuer is taken.
	CreateProvider(ctx context.Context, p ExternalProvider) (ExternalProvider, error)
	// ListProviders returns every provider, by name.
	ListProviders(ctx context.Context) ([]ExternalProvider, error)
	GetProvider(ctx context.Context, id string) (ExternalProvider, error)
	// DeleteProvider deletes the provider and returns it; ErrConflict, and nothing deleted, when an account would be
	// left with no way to sign in (no password, no passkey, no identity at another provider).
	DeleteProvider(ctx context.Context, id string) (ExternalProvider, error)
	// SetProviderSignIn turns sign-in through the provider off or back on, and returns it.
	SetProviderSignIn(ctx context.Context, id string, off bool) (ExternalProvider, error)
	// LinkIdentity stores i; ErrConflict when its (issuer, subject) is linked already, ErrProviderGone when no provider
	// has its issuer. CreateExternalUser and AcceptInvite (with an identity) write nothing on either.
	LinkIdentity(ctx context.Context, i ExternalIdentity) (ExternalIdentity, error)
	GetIdentity(ctx context.Context, issuer, subject string) (ExternalIdentity, error)
	// ListIdentities returns the user's identities, oldest first.
	ListIdentities(ctx context.Context, userID string) ([]ExternalIdentity, error)
	// IdentityUsed records a sign-in with the identity, and the email the provider gave.
	IdentityUsed(ctx context.Context, id, email string, at time.Time) error
	// UnlinkIdentity deletes one of the user's identities and returns it: ErrNotFound, or ErrConflict when it is the
	// account's last way to sign in.
	UnlinkIdentity(ctx context.Context, userID, id string) (ExternalIdentity, error)
	// CreateExternalUser creates u, with no password, and links i to it, at once; ErrConflict when the email is taken
	// or the identity linked.
	CreateExternalUser(ctx context.Context, u User, i ExternalIdentity) (User, error)
}

// ExternalClaims is who a provider signed in, from its verified ID token.
type ExternalClaims struct {
	Subject string
	Email   string
	// EmailVerified is the provider's word: an email is trusted only with it.
	EmailVerified bool
	Name          string
	// Username is the provider's preferred_username, as it sent it: a new account takes it when it is a valid
	// username no one has.
	Username string
	// AuthTime is when the person last proved who they are there (auth_time); zero when it didn't say.
	AuthTime time.Time
}

// ExternalFlow is one sign-in at a provider: what the authorization request carries and its response is checked
// against. Fresh asks the provider for the person's credentials again (prompt=login, max_age=0).
type ExternalFlow struct {
	State, Nonce, Verifier, RedirectURL string
	Fresh                               bool
}

// Kinds of failure at a provider.
var (
	ErrProviderDown    = errors.New("the provider can't be reached")
	ErrProviderRefused = errors.New("the provider refused the sign-in")
	// ErrProviderGone: no provider has the identity's issuer (removed meanwhile); nothing was written.
	ErrProviderGone = errors.New("the identity's provider was removed")
)

// Federation is the client side of OpenID Connect: the code flow at an external provider (PKCE S256, state, nonce,
// iss checked per RFC 9207). Failures wrap ErrProviderDown or ErrProviderRefused.
type Federation interface {
	// Discover checks issuer serves an OpenID Connect configuration.
	Discover(ctx context.Context, issuer string) error
	// AuthURL is where to send the browser to sign in at p.
	AuthURL(ctx context.Context, p ExternalProvider, f ExternalFlow) (string, error)
	// Finish checks the authorization response the browser came back with, redeems its code with secret (p's
	// client secret, unsealed) and verifies the ID token: signature, issuer, audience, expiry, nonce.
	Finish(ctx context.Context, p ExternalProvider, secret string, f ExternalFlow, response url.Values) (ExternalClaims, error)
}
