package auth

import (
	"context"
	"errors"
	"fmt"
	"net/url"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The fake's providers and identities are the accounts module's fake's; kipitid adds the admin's provider writes and
// the apps' sign-in requests.

func (f *fakeRepos) GetAuthRequest(_ context.Context, id string) (domain.AuthRequest, error) {
	if err := f.err("GetAuthRequest"); err != nil {
		return domain.AuthRequest{}, err
	}
	r, ok := f.requests[id]
	if !ok {
		return domain.AuthRequest{}, domain.ErrNotFound
	}
	return r, nil
}

// GetProvider is the module's fake's, failing as kipitid's store does.
func (f *fakeRepos) GetProvider(ctx context.Context, id string) (domain.ExternalProvider, error) {
	p, err := f.Fake.GetProvider(ctx, id)
	if errors.Is(err, accounts.ErrNotFound) {
		err = domain.ErrNotFound
	}
	return p, err
}

func (f *fakeRepos) CreateProvider(ctx context.Context, p domain.ExternalProvider) (domain.ExternalProvider, error) {
	if err := f.err("CreateProvider"); err != nil {
		return domain.ExternalProvider{}, err
	}
	ps, _ := f.ListProviders(ctx)
	for _, o := range ps {
		if o.Issuer == p.Issuer {
			return domain.ExternalProvider{}, domain.ErrConflict
		}
	}
	return f.AddProvider(p), nil
}

func (f *fakeRepos) SetProviderSignIn(ctx context.Context, id string, off bool) (domain.ExternalProvider, error) {
	if err := f.err("SetProviderSignIn"); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, err := f.GetProvider(ctx, id)
	if err != nil {
		return domain.ExternalProvider{}, err
	}
	p.SignInOff = off
	f.PutProvider(p)
	return p, nil
}

// DeleteProvider refuses to leave an account of its issuer no way to sign in, as the store does.
func (f *fakeRepos) DeleteProvider(ctx context.Context, id string) (domain.ExternalProvider, error) {
	if err := f.err("DeleteProvider"); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, err := f.GetProvider(ctx, id)
	if err != nil {
		return domain.ExternalProvider{}, err
	}
	users, _ := f.ListUsers(ctx)
	for _, u := range users {
		is, _ := f.ListIdentities(ctx, u.ID)
		for _, i := range is {
			if i.Issuer == p.Issuer && !f.SignsIn(u.ID, i.ID, p.ID) {
				return domain.ExternalProvider{}, domain.ErrConflict
			}
		}
	}
	f.RemoveProvider(id)
	return p, nil
}

// fakeFederation is a provider that signs in whoever claims says, once its authorization URL was followed.
type fakeFederation struct {
	// down fails discovery and the authorization URL; err fails Finish.
	down bool
	err  error
	// claims is who the next sign-in is; flows the authorization requests made; secret the last one given.
	claims domain.ExternalClaims
	flows  []domain.ExternalFlow
	secret string
}

func (f *fakeFederation) Discover(context.Context, string) error {
	if f.down {
		return fmt.Errorf("%w: no answer", domain.ErrProviderDown)
	}
	return nil
}

func (f *fakeFederation) AuthURL(ctx context.Context, p domain.ExternalProvider, fl domain.ExternalFlow) (string, error) {
	if err := f.Discover(ctx, p.Issuer); err != nil {
		return "", err
	}
	f.flows = append(f.flows, fl)
	return p.Issuer + "/authorize?state=" + url.QueryEscape(fl.State), nil
}

func (f *fakeFederation) Finish(_ context.Context, _ domain.ExternalProvider, secret string, fl domain.ExternalFlow, resp url.Values) (domain.ExternalClaims, error) {
	f.secret = secret
	if resp.Get("state") != fl.State {
		return domain.ExternalClaims{}, fmt.Errorf("%w: wrong state", domain.ErrProviderRefused)
	}
	return f.claims, f.err
}
