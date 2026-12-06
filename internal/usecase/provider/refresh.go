package provider

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// ScopeOfflineAccess asks for a refresh token: oidc apps only, after consent.
const ScopeOfflineAccess = "offline_access"

// ErrRefreshInvalid is a refresh token that gives nothing: unknown, used, expired, or its person or app gone.
var ErrRefreshInvalid = errors.New("refresh token unknown, used, expired or revoked")

// NewRefreshToken starts a family of refresh tokens for the app of r, a code exchanged with offline_access, and
// returns its first token, shown this once. Its session signed out since the code was exchanged, there is none.
func (s *Service) NewRefreshToken(ctx context.Context, r domain.AuthRequest) (string, error) {
	_ = s.repos.DeleteExpiredRefreshTokens(ctx, s.now())
	token, t := s.nextRefresh(domain.RefreshToken{UserID: r.UserID, ClientID: r.ClientID, SessionID: r.SessionID, Scopes: r.Scopes,
		AMR: r.AMR, AuthTime: r.AuthTime})
	if err := s.repos.CreateRefreshToken(ctx, t); err != nil {
		return "", invalidIf(err, domain.ErrNotFound)
	}
	return token, nil
}

// Refresh returns the grant of refresh token token while it gives tokens: unused, unexpired, and its person still
// able to sign in to its app with offline_access granted. A used one coming back was copied: its family ends.
func (s *Service) Refresh(ctx context.Context, token string) (domain.RefreshToken, error) {
	t, err := s.repos.GetRefreshToken(ctx, hashCode(token))
	switch {
	case domain.IsKind(err, domain.ErrNotFound):
		return domain.RefreshToken{}, ErrRefreshInvalid
	case err != nil:
		return domain.RefreshToken{}, err
	case t.UsedAt != nil:
		return domain.RefreshToken{}, s.reused(ctx, t)
	case !s.now().Before(t.ExpiresAt):
		return domain.RefreshToken{}, ErrRefreshInvalid
	}
	c, err := s.Client(ctx, t.ClientID)
	if err != nil {
		return domain.RefreshToken{}, invalidIf(err, ErrUnknownClient)
	}
	u, err := s.user(ctx, t.UserID)
	if err != nil {
		return domain.RefreshToken{}, invalidIf(err, ErrUserGone)
	}
	g, err := s.repos.GetGrant(ctx, t.UserID, t.ClientID)
	if err != nil {
		return domain.RefreshToken{}, invalidIf(err, domain.ErrNotFound)
	}
	if !ProfileOf(c).Refresh || !slices.Contains(g.Scopes, ScopeOfflineAccess) || !c.Allows(u.Groups) {
		return domain.RefreshToken{}, ErrRefreshInvalid
	}
	return t, nil
}

// RotateRefresh swaps t, which Refresh returned, for the next token of its family, shown this once. Of two uses of
// one token at once, the second is a reuse.
func (s *Service) RotateRefresh(ctx context.Context, t domain.RefreshToken) (string, error) {
	token, next := s.nextRefresh(t)
	if err := s.repos.RotateRefreshToken(ctx, t.ID, s.now(), next); domain.IsKind(err, domain.ErrNotFound) {
		return "", s.reused(ctx, t)
	} else if err != nil {
		return "", err
	}
	return token, nil
}

// RefreshTokenOf is the person of clientID's refresh token token, for the revocation endpoint.
func (s *Service) RefreshTokenOf(ctx context.Context, clientID, token string) (userID string, err error) {
	t, err := s.repos.GetRefreshToken(ctx, hashCode(token))
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && t.ClientID != clientID {
		return "", ErrRefreshInvalid
	}
	return t.UserID, err
}

// RevokeRefresh ends the family of token when it is clientID's (RFC 7009); anything else changes nothing.
func (s *Service) RevokeRefresh(ctx context.Context, clientID, token string) error {
	t, err := s.repos.GetRefreshToken(ctx, hashCode(token))
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && t.ClientID != clientID {
		return nil
	}
	if err != nil {
		return err
	}
	return s.repos.DeleteRefreshFamily(ctx, clientID, t.Family)
}

// nextRefresh is a new token of t's family (a new family when t has none), with its grant: it lasts RefreshIdle,
// never past RefreshMaxAge from the sign-in.
func (s *Service) nextRefresh(t domain.RefreshToken) (string, domain.RefreshToken) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	t.ID, t.TokenHash, t.CreatedAt, t.UsedAt = ids.New(), hashCode(token), s.now(), nil
	if t.Family == "" {
		t.Family = t.ID
	}
	t.ExpiresAt = t.CreatedAt.Add(RefreshIdle)
	if end := t.AuthTime.Add(RefreshMaxAge); end.Before(t.ExpiresAt) {
		t.ExpiresAt = end
	}
	return token, t
}

// reused ends t's family, audited: t, used already, came back.
func (s *Service) reused(ctx context.Context, t domain.RefreshToken) error {
	if err := s.repos.DeleteRefreshFamily(ctx, t.ClientID, t.Family); err != nil {
		return err
	}
	u, _ := s.repos.GetUser(ctx, t.UserID)
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditRefreshReused, Email: u.Email, Detail: t.ClientID})
	return ErrRefreshInvalid
}

// invalidIf is ErrRefreshInvalid for an err that is gone, err otherwise.
func invalidIf(err, gone error) error {
	if errors.Is(err, gone) {
		return ErrRefreshInvalid
	}
	return err
}
