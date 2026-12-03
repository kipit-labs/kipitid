package domain

import (
	"context"
	"errors"
	"net/url"

	"github.com/kipit-labs/kipitid/accounts"
)

// The outside providers and their identities are the accounts module's: kipitid's admins add the providers.
type (
	ExternalPolicy   = accounts.ProviderPolicy
	ExternalProvider = accounts.Provider
	ExternalIdentity = accounts.ExternalIdentity
	// ExternalClaims is who a provider signed in, from its verified ID token.
	ExternalClaims = accounts.Identity
	// ExternalFlow is one sign-in at a provider: what the authorization request carries and its response is checked
	// against.
	ExternalFlow = accounts.Flow
)

const (
	// ExternalLinkOnly refuses someone no account is linked to: they need an account (and link the provider from
	// it) or an invite.
	ExternalLinkOnly = accounts.ProviderLinkOnly
	// ExternalCreate makes them an account from their verified email, optionally of listed domains only.
	ExternalCreate = accounts.ProviderCreate
)

// ExternalRepository keeps the providers kipitid's admins add; the identities linked through them are the accounts
// module's (accounts.IdentityRepo), which refuses one whose issuer no provider has (ErrProviderGone).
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
}

// Kinds of failure at a provider.
var (
	ErrProviderDown = errors.New("the provider can't be reached")
	// ErrProviderRefused is the accounts module's: a failure wrapping it is a refusal, any other the provider down.
	ErrProviderRefused = accounts.ErrProviderRefused
	// ErrProviderGone: no provider has the identity's issuer (removed meanwhile); nothing was written.
	ErrProviderGone = accounts.ErrProviderGone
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
