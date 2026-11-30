package oidc

import (
	"crypto/rsa"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// client is a configured app as op sees it: confidential, code flow only, no refresh tokens.
type client struct{ domain.OIDCClient }

var _ op.Client = client{}

func (c client) GetID() string                    { return c.ID }
func (c client) RedirectURIs() []string           { return c.OIDCClient.RedirectURIs }
func (c client) PostLogoutRedirectURIs() []string { return c.OIDCClient.PostLogoutRedirectURIs }
func (c client) ApplicationType() op.ApplicationType {
	if c.Public { // its own scheme, and loopback redirects on any port (RFC 8252)
		return op.ApplicationTypeNative
	}
	return op.ApplicationTypeWeb
}

// AuthMethod is none for a public app: op then insists on PKCE at the token endpoint.
func (c client) AuthMethod() zoidc.AuthMethod {
	if c.Public {
		return zoidc.AuthMethodNone
	}
	return zoidc.AuthMethodBasic
}
func (client) ResponseTypes() []zoidc.ResponseType {
	return []zoidc.ResponseType{zoidc.ResponseTypeCode}
}

// GrantTypes adds refresh tokens for the profiles that have them: op gives one only to a code with offline_access.
func (c client) GrantTypes() []zoidc.GrantType {
	if provider.ProfileOf(c.OIDCClient).Refresh {
		return []zoidc.GrantType{zoidc.GrantTypeCode, zoidc.GrantTypeRefreshToken}
	}
	return []zoidc.GrantType{zoidc.GrantTypeCode}
}

func (client) LoginURL(id string) string           { return loginPath + "?id=" + id }
func (client) AccessTokenType() op.AccessTokenType { return op.AccessTokenTypeJWT }
func (client) IDTokenLifetime() time.Duration      { return provider.TokenTTL }
func (client) DevMode() bool                       { return false }
func (client) RestrictAdditionalIdTokenScopes() func([]string) []string {
	return func(s []string) []string { return s }
}
func (client) RestrictAdditionalAccessTokenScopes() func([]string) []string {
	return func(s []string) []string { return s }
}

// IsScopeAllowed lets kipitid's own scopes through as the client's profile allows, next to the standard ones op
// always keeps: op drops the others from the request.
func (c client) IsScopeAllowed(scope string) bool {
	return provider.ProfileOf(c.OIDCClient).Allows(scope)
}

// IDTokenUserinfoClaimsAssertion puts the claims in the ID token too: an app needs no userinfo call.
func (client) IDTokenUserinfoClaimsAssertion() bool { return true }
func (client) ClockSkew() time.Duration             { return 0 }

// authRequest is a sign-in request as op sees it.
type authRequest struct{ domain.AuthRequest }

var _ op.AuthRequest = authRequest{}

func (r authRequest) GetID() string                     { return r.ID }
func (r authRequest) GetACR() string                    { return provider.ACR(r.AMR) }
func (r authRequest) GetAMR() []string                  { return r.AMR }
func (r authRequest) GetAudience() []string             { return []string{r.ClientID} }
func (r authRequest) GetAuthTime() time.Time            { return r.AuthTime }
func (r authRequest) GetClientID() string               { return r.ClientID }
func (r authRequest) GetNonce() string                  { return r.Nonce }
func (r authRequest) GetRedirectURI() string            { return r.RedirectURI }
func (r authRequest) GetScopes() []string               { return r.Scopes }
func (r authRequest) GetState() string                  { return r.State }
func (r authRequest) GetSubject() string                { return r.UserID }
func (r authRequest) Done() bool                        { return r.UserID != "" }
func (authRequest) GetResponseMode() zoidc.ResponseMode { return zoidc.ResponseModeQuery }
func (authRequest) GetResponseType() zoidc.ResponseType { return zoidc.ResponseTypeCode }
func (r authRequest) GetCodeChallenge() *zoidc.CodeChallenge {
	return &zoidc.CodeChallenge{Challenge: r.CodeChallenge, Method: zoidc.CodeChallengeMethodS256}
}

func (r authRequest) sid() string { return r.SessionID }

// refreshRequest is a refresh token's grant as op sees it; op may narrow its scopes for this use (SetCurrentScopes),
// never the family's.
type refreshRequest struct {
	domain.RefreshToken
	current []string
}

var _ op.RefreshTokenRequest = (*refreshRequest)(nil)

func (r *refreshRequest) GetACR() string              { return provider.ACR(r.AMR) }
func (r *refreshRequest) GetAMR() []string            { return r.AMR }
func (r *refreshRequest) GetAudience() []string       { return []string{r.ClientID} }
func (r *refreshRequest) GetAuthTime() time.Time      { return r.AuthTime }
func (r *refreshRequest) GetClientID() string         { return r.ClientID }
func (r *refreshRequest) GetSubject() string          { return r.UserID }
func (r *refreshRequest) SetCurrentScopes(s []string) { r.current = s }
func (r *refreshRequest) sid() string                 { return r.SessionID }
func (r *refreshRequest) GetScopes() []string {
	if r.current != nil {
		return r.current
	}
	return r.Scopes
}

type signingKey struct {
	id  string
	key *rsa.PrivateKey
}

func (k signingKey) SignatureAlgorithm() jose.SignatureAlgorithm { return jose.RS256 }
func (k signingKey) Key() any                                    { return k.key }
func (k signingKey) ID() string                                  { return k.id }

type publicKey struct{ provider.PublicKey }

func (k publicKey) ID() string                       { return k.PublicKey.ID }
func (publicKey) Algorithm() jose.SignatureAlgorithm { return jose.RS256 }
func (publicKey) Use() string                        { return "sig" }
func (k publicKey) Key() any                         { return k.PublicKey.Key }
