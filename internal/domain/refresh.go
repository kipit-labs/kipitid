package domain

import (
	"context"
	"time"
)

// RefreshToken lets an oidc app get new tokens for a person while they are away (offline_access). Kept as SHA-256
// only, it is swapped for a new one of its family at each use; a used one coming back (stolen, or replayed) ends the
// whole family.
type RefreshToken struct {
	ID        string
	TokenHash string
	// Family is the ID of the family's first token, the one the code exchange gave.
	Family   string
	UserID   string
	ClientID string
	// SessionID is the kipitid session the person signed in with: signing it out ends the family.
	SessionID string
	// Scopes are those of the sign-in; AuthTime and AMR when and how it happened.
	Scopes    []string
	AMR       []string
	AuthTime  time.Time
	CreatedAt time.Time
	ExpiresAt time.Time
	// UsedAt is when it was swapped for a new one; nil while it is its family's current token.
	UsedAt *time.Time
}

// RefreshTokenRepository keeps the refresh tokens. Signing a session out (SessionRepository's DeleteSession,
// DeleteSessionByID, DeleteUserSessions), deleting a grant, a client or a user end theirs in the same write. A
// session running out (ExpireSession, DeleteExpiredSessions) ends none: they are offline_access, made to outlive it.
type RefreshTokenRepository interface {
	// CreateRefreshToken starts a family: ErrNotFound when its session is gone, so none outlives a sign-out made
	// while its code was exchanged.
	CreateRefreshToken(ctx context.Context, t RefreshToken) error
	// GetRefreshToken is ErrNotFound for a hash that isn't one.
	GetRefreshToken(ctx context.Context, tokenHash string) (RefreshToken, error)
	// RotateRefreshToken marks token oldID used at at and stores next, at once: ErrNotFound when oldID is gone or
	// was used already, so of two uses of one token only one gets a new token.
	RotateRefreshToken(ctx context.Context, oldID string, at time.Time, next RefreshToken) error
	// DeleteRefreshFamily deletes the tokens of clientID's family.
	DeleteRefreshFamily(ctx context.Context, clientID, family string) error
	// DeleteExpiredRefreshTokens deletes the tokens expired at at.
	DeleteExpiredRefreshTokens(ctx context.Context, at time.Time) error
}
