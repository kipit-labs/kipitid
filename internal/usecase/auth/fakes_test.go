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
	now   func() time.Time
	ext   fakeExternal
	brand domain.Branding
	logo  []byte
}

var errStorage = accountstest.ErrStorage

func newFakeRepos(now func() time.Time) *fakeRepos {
	return &fakeRepos{Fake: accountstest.NewFake(domain.Account, now), now: now,
		ext: fakeExternal{providers: map[string]domain.ExternalProvider{}, identities: map[string]domain.ExternalIdentity{},
			requests: map[string]domain.AuthRequest{}}}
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

func (f *fakeRepos) SetSessionConfirmed(_ context.Context, tokenHash string, at time.Time) error {
	if err := f.ConfirmSession(tokenHash, at); err != nil {
		return err
	}
	return f.err("SetSessionConfirmed")
}

// AcceptExternalInvite is AcceptInvite, the identity linked in the same transaction.
func (f *fakeRepos) AcceptExternalInvite(ctx context.Context, tokenHash string, u domain.User, ext domain.ExternalIdentity) (domain.User, error) {
	if _, err := f.GetIdentity(ctx, ext.Issuer, ext.Subject); err == nil {
		return domain.User{}, domain.ErrConflict
	}
	created, err := f.AcceptInvite(ctx, tokenHash, u)
	if err != nil {
		return domain.User{}, err
	}
	ext.UserID = created.ID
	if _, err = f.LinkIdentity(ctx, ext); err != nil {
		f.Forget(created.ID) // shortcut: the invite stays used, which the store's rollback undoes; no test reuses it
		return domain.User{}, err
	}
	return created, nil
}
