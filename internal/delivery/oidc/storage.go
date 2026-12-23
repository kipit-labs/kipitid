package oidc

import (
	"context"
	"errors"
	"slices"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// storage is op's view of kipitid: every rule is the provider's or auth's, this only translates.
type storage struct {
	svc  *provider.Service
	auth *auth.Service
}

var (
	_ op.Storage                        = (*storage)(nil)
	_ op.CanSetUserinfoFromRequest      = (*storage)(nil)
	_ op.CanTerminateSessionFromRequest = (*storage)(nil)
)

var errUnsupported = errors.New("not supported by kipitid")

func (s *storage) GetClientByClientID(ctx context.Context, id string) (op.Client, error) {
	c, err := s.svc.Client(ctx, id)
	if err != nil {
		return nil, err
	}
	return client{c}, nil
}

func (s *storage) AuthorizeClientIDSecret(ctx context.Context, id, secret string) error {
	return s.svc.CheckSecret(ctx, id, secret)
}

func (s *storage) CreateAuthRequest(ctx context.Context, r *zoidc.AuthRequest, _ string) (op.AuthRequest, error) {
	if r.ResponseMode != "" && r.ResponseMode != zoidc.ResponseModeQuery {
		return nil, zoidc.ErrInvalidRequest().WithDescription("only response_mode=query is supported")
	}
	browser, _ := ctx.Value(browserKey{}).(string)
	var maxAge *time.Duration
	if r.MaxAge != nil { // op made prompt=login max_age=0
		d := time.Duration(*r.MaxAge) * time.Second
		maxAge = &d
	}
	req, err := s.svc.NewAuthRequest(ctx, domain.AuthRequest{ClientID: r.ClientID, RedirectURI: r.RedirectURI, State: r.State,
		Nonce: r.Nonce, Scopes: r.Scopes, CodeChallenge: r.CodeChallenge, PromptNone: slices.Contains(r.Prompt, zoidc.PromptNone),
		PromptConsent: slices.Contains(r.Prompt, zoidc.PromptConsent), MaxAge: maxAge}, string(r.CodeChallengeMethod), browser)
	if err != nil {
		return nil, authorizeError(err)
	}
	return authRequest{req}, nil
}

// authorizeError is what the app hears of a refused request, at its redirect URI.
func authorizeError(err error) error {
	switch {
	case domain.IsKind(err, domain.ErrInvalid):
		return zoidc.ErrInvalidRequest().WithDescription("%s", err.Error())
	case errors.Is(err, provider.ErrBusy):
		return &zoidc.Error{ErrorType: "temporarily_unavailable", Description: err.Error()}
	}
	return err
}

// AuthRequestByID is for op's authorize callback, which kipitid doesn't route: login completes requests, from the
// browser that made them.
func (s *storage) AuthRequestByID(context.Context, string) (op.AuthRequest, error) {
	return nil, errUnsupported
}

func (s *storage) AuthRequestByCode(ctx context.Context, code string) (op.AuthRequest, error) {
	r, err := s.svc.ExchangeCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return authRequest{r}, nil
}

func (s *storage) SaveAuthCode(ctx context.Context, id, code string) error {
	return s.svc.SaveCode(ctx, id, code)
}

func (s *storage) DeleteAuthRequest(ctx context.Context, id string) error {
	return s.svc.DeleteAuthRequest(ctx, id)
}

func (s *storage) CreateAccessToken(_ context.Context, r op.TokenRequest) (string, time.Time, error) {
	var amr []string
	if a, ok := r.(interface{ GetAMR() []string }); ok {
		amr = a.GetAMR()
	}
	id, exp := s.svc.NewAccessToken(r.GetAudience()[0], r.GetScopes(), amr) // the code's request: its audience is the app
	return id, exp, nil
}

// SetUserinfoFromRequest fills the ID token, with the sid of the kipitid session that signed in: op sets no sid, and
// userinfo has none.
func (s *storage) SetUserinfoFromRequest(ctx context.Context, info *zoidc.UserInfo, r op.IDTokenRequest, scopes []string) error {
	if err := s.userinfo(ctx, info, r.GetClientID(), r.GetSubject(), scopes, r.GetAMR()); err != nil {
		return err
	}
	if sr, ok := r.(interface{ sid() string }); ok && sr.sid() != "" {
		info.AppendClaims("sid", sr.sid())
	}
	return nil
}

func (s *storage) SetUserinfoFromToken(ctx context.Context, info *zoidc.UserInfo, tokenID, subject, _ string) error {
	clientID, amr, scopes := provider.AccessTokenGrant(tokenID)
	return s.userinfo(ctx, info, clientID, subject, scopes, amr)
}

func (s *storage) userinfo(ctx context.Context, info *zoidc.UserInfo, clientID, subject string, scopes, amr []string) error {
	c, err := s.svc.Claims(ctx, clientID, subject, scopes, amr)
	if err != nil {
		return err
	}
	info.Subject = c.Subject
	if c.Groups != nil {
		info.AppendClaims("groups", c.Groups)
	}
	if c.Email != "" {
		info.Email = c.Email
		info.AppendClaims("email_verified", c.EmailVerified) // false is said, not left out: apps must not trust an unverified email
	}
	if c.Name != "" {
		info.Name = c.Name
	}
	info.PreferredUsername = c.Username
	info.Picture = c.Picture
	if c.Locale != "" {
		info.AppendClaims("locale", c.Locale)
	}
	if c.Unit != "" {
		info.AppendClaims("kipitid_unit", c.Unit)
	}
	return nil
}

// TerminateSessionFromRequest ends the browser's kipitid session when the hint is an ID token kipitid gave a
// configured app (its azp) for the browser's user: signing out of an app signs out of kipitid (and so, later, of
// every app). Without one, nothing ends, so a link from anywhere, or an API holding an access token, can't sign
// people out. An expired ID token, which may have leaked since, needs the user's yes: the browser goes to the web
// app's confirmation, which comes back confirmed.
func (s *storage) TerminateSessionFromRequest(ctx context.Context, r *op.EndSessionRequest) (string, error) {
	token, _ := ctx.Value(sessionKey{}).(string)
	u, _, err := s.auth.Authenticate(ctx, token)
	switch {
	case errors.Is(err, auth.ErrSignedOut):
	case err != nil:
		return "", err
	case r.IDTokenHintClaims == nil || r.UserID != u.ID:
	case !s.known(ctx, r.IDTokenHintClaims.AuthorizedParty):
	case !r.IDTokenHintClaims.GetExpiration().After(time.Now()) && ctx.Value(confirmedKey{}) == nil:
		query, _ := ctx.Value(queryKey{}).(string)
		return confirmSignOutPath + "?" + query, nil
	default:
		if err := s.auth.Logout(ctx, token); err != nil {
			return "", err
		}
		s.svc.SignedOut(ctx, u, r.ClientID)
	}
	return r.RedirectURI, nil
}

func (s *storage) known(ctx context.Context, clientID string) bool {
	_, err := s.svc.Client(ctx, clientID)
	return err == nil
}

func (s *storage) TerminateSession(context.Context, string, string) error { return errUnsupported }

func (s *storage) SigningKey(ctx context.Context) (op.SigningKey, error) {
	id, key, err := s.svc.SigningKey(ctx)
	if err != nil {
		return nil, err
	}
	return signingKey{id, key}, nil
}

func (s *storage) SignatureAlgorithms(context.Context) ([]jose.SignatureAlgorithm, error) {
	return []jose.SignatureAlgorithm{jose.RS256}, nil
}

func (s *storage) KeySet(ctx context.Context) ([]op.Key, error) { return keySet(s.svc.PublicKeys(ctx)) }

func keySet(keys []provider.PublicKey, err error) ([]op.Key, error) {
	out := make([]op.Key, len(keys))
	for i, k := range keys {
		out[i] = publicKey{k}
	}
	return out, err
}

// hintKeys verifies the ID tokens apps send back to sign out with every key kipitid signed with: an app's session,
// and its ID token, outlive a key rotation.
type hintKeys struct{ *storage }

func (h hintKeys) KeySet(ctx context.Context) ([]op.Key, error) {
	return keySet(h.svc.AllPublicKeys(ctx))
}

func (s *storage) Health(context.Context) error { return nil }

// CreateAccessAndRefreshTokens is op's for a code with offline_access, which starts a family of refresh tokens, and
// for a refresh token, swapped for the next of its family.
func (s *storage) CreateAccessAndRefreshTokens(ctx context.Context, r op.TokenRequest, _ string) (string, string, time.Time, error) {
	var refresh string
	var err error
	switch r := r.(type) {
	case authRequest:
		refresh, err = s.svc.NewRefreshToken(ctx, r.AuthRequest)
	case *refreshRequest:
		refresh, err = s.svc.RotateRefresh(ctx, r.RefreshToken)
	default:
		return "", "", time.Time{}, errUnsupported
	}
	if errors.Is(err, provider.ErrRefreshInvalid) {
		return "", "", time.Time{}, zoidc.ErrInvalidGrant()
	} else if err != nil {
		return "", "", time.Time{}, err
	}
	amr := r.(interface{ GetAMR() []string }).GetAMR()
	id, exp := s.svc.NewAccessToken(r.GetAudience()[0], r.GetScopes(), amr)
	return id, refresh, exp, nil
}

func (s *storage) TokenRequestByRefreshToken(ctx context.Context, token string) (op.RefreshTokenRequest, error) {
	t, err := s.svc.Refresh(ctx, token)
	if err != nil {
		return nil, err
	}
	return &refreshRequest{RefreshToken: t}, nil
}

// GetRefreshTokenInfo names the token itself as its id: RevokeToken looks it up again, for the app that sent it.
func (s *storage) GetRefreshTokenInfo(ctx context.Context, clientID, token string) (string, string, error) {
	userID, err := s.svc.RefreshTokenOf(ctx, clientID, token)
	if errors.Is(err, provider.ErrRefreshInvalid) {
		return "", "", op.ErrInvalidRefreshToken
	}
	return userID, token, err
}

// RevokeToken ends the family of clientID's refresh token. An access token is a JWT that lasts minutes: nothing to
// revoke, and RFC 7009 answers the same.
func (s *storage) RevokeToken(ctx context.Context, token, _, clientID string) *zoidc.Error {
	if err := s.svc.RevokeRefresh(ctx, clientID, token); err != nil {
		return zoidc.ErrServerError().WithParent(err)
	}
	return nil
}

// What kipitid doesn't do: introspection, JWT profile grants.

func (s *storage) SetUserinfoFromScopes(context.Context, *zoidc.UserInfo, string, string, []string) error {
	return nil // deprecated by op: SetUserinfoFromRequest does it
}

func (s *storage) SetIntrospectionFromToken(context.Context, *zoidc.IntrospectionResponse, string, string, string) error {
	return errUnsupported
}

func (s *storage) GetPrivateClaimsFromScopes(context.Context, string, string, []string) (map[string]any, error) {
	return nil, nil
}

func (s *storage) GetKeyByIDAndClientID(context.Context, string, string) (*jose.JSONWebKey, error) {
	return nil, errUnsupported
}

func (s *storage) ValidateJWTProfileScopes(context.Context, string, []string) ([]string, error) {
	return nil, errUnsupported
}
