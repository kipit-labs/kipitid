package auth

import (
	"context"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// fakeRepos is the accounts module's in-memory store, and kipitid's own storage beside it: providers, identities,
// branding, the apps' sign-in requests. Fail (the module's) makes kipitid's methods fail too.
type fakeRepos struct {
	*accountstest.Fake[domain.User]
	now func() time.Time
	// requests are the apps' sign-in requests, by ID.
	requests map[string]domain.AuthRequest
	brand    domain.Branding
	logo     []byte
}

var errStorage = accountstest.ErrStorage

func newFakeRepos(now func() time.Time) *fakeRepos {
	return &fakeRepos{Fake: accountstest.NewFake(domain.Account, now), now: now, requests: map[string]domain.AuthRequest{}}
}

func (f *fakeRepos) err(method string) error {
	if f.Fail[method] {
		return errStorage
	}
	return nil
}

func (f *fakeRepos) UpdateProfile(ctx context.Context, u domain.User) error {
	o, err := f.GetUser(ctx, u.ID)
	if err != nil {
		return err
	}
	o.Name, o.Language, o.Unit, o.Visibility = u.Name, u.Language, u.Unit, u.Visibility
	f.Put(o)
	return nil
}
