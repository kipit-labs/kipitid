package auth

import (
	"context"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func (f *fakeRepos) SetSessionMFA(_ context.Context, tokenHash string, amr []string, at time.Time) error {
	s, ok := f.sessions[tokenHash]
	if !ok {
		return domain.ErrNotFound
	}
	s.AMR, s.MFAAt = amr, &at
	f.sessions[tokenHash] = s
	return f.err("SetSessionMFA")
}
