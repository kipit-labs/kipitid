package provider

import (
	"context"
	"maps"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The refresh tokens, by hash, as the SQLite store keeps them: started from a session still there, swapped once, and
// gone with their grant.

func (f *fakeRepos) CreateRefreshToken(_ context.Context, t domain.RefreshToken) error {
	if err := f.err("CreateRefreshToken"); err != nil {
		return err
	}
	if _, ok := f.sessions[t.SessionID]; !ok {
		return domain.ErrNotFound
	}
	f.refresh[t.TokenHash] = t
	return nil
}

func (f *fakeRepos) GetRefreshToken(_ context.Context, hash string) (domain.RefreshToken, error) {
	if err := f.err("GetRefreshToken"); err != nil {
		return domain.RefreshToken{}, err
	}
	t, ok := f.refresh[hash]
	if !ok {
		return t, domain.ErrNotFound
	}
	return t, nil
}

func (f *fakeRepos) RotateRefreshToken(_ context.Context, oldID string, at time.Time, next domain.RefreshToken) error {
	if err := f.err("RotateRefreshToken"); err != nil {
		return err
	}
	for h, t := range f.refresh {
		if t.ID == oldID && t.UsedAt == nil {
			t.UsedAt = &at
			f.refresh[h], f.refresh[next.TokenHash] = t, next
			return nil
		}
	}
	return domain.ErrNotFound
}

func (f *fakeRepos) DeleteRefreshFamily(_ context.Context, clientID, family string) error {
	if err := f.err("DeleteRefreshFamily"); err != nil {
		return err
	}
	maps.DeleteFunc(f.refresh, func(_ string, t domain.RefreshToken) bool { return t.ClientID == clientID && t.Family == family })
	return nil
}

func (f *fakeRepos) DeleteExpiredRefreshTokens(_ context.Context, at time.Time) error {
	maps.DeleteFunc(f.refresh, func(_ string, t domain.RefreshToken) bool { return !t.ExpiresAt.After(at) })
	return f.err("DeleteExpiredRefreshTokens")
}
