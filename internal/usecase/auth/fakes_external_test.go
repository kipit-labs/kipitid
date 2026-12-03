package auth

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/ids"
)

// fakeExternal is fakeRepos' providers and identities, by ID.
type fakeExternal struct {
	providers  map[string]domain.ExternalProvider
	identities map[string]domain.ExternalIdentity
	// racing runs as an identity is about to be linked, or an account made with one: what happens meanwhile.
	racing func()
	// requests are the apps' sign-in requests, by ID.
	requests map[string]domain.AuthRequest
}

func (f *fakeRepos) GetAuthRequest(_ context.Context, id string) (domain.AuthRequest, error) {
	if err := f.err("GetAuthRequest"); err != nil {
		return domain.AuthRequest{}, err
	}
	r, ok := f.ext.requests[id]
	if !ok {
		return domain.AuthRequest{}, domain.ErrNotFound
	}
	return r, nil
}

func (f *fakeRepos) CreateProvider(_ context.Context, p domain.ExternalProvider) (domain.ExternalProvider, error) {
	if err := f.err("CreateProvider"); err != nil {
		return domain.ExternalProvider{}, err
	}
	for _, o := range f.ext.providers {
		if o.Issuer == p.Issuer {
			return domain.ExternalProvider{}, domain.ErrConflict
		}
	}
	p.ID, p.CreatedAt = ids.New(), f.now()
	f.ext.providers[p.ID] = p
	return p, nil
}

func (f *fakeRepos) ListProviders(context.Context) ([]domain.ExternalProvider, error) {
	out := []domain.ExternalProvider{}
	for _, p := range f.ext.providers {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b domain.ExternalProvider) int { return strings.Compare(a.Name, b.Name) })
	return out, f.err("ListProviders")
}

func (f *fakeRepos) GetProvider(_ context.Context, id string) (domain.ExternalProvider, error) {
	if err := f.err("GetProvider"); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, ok := f.ext.providers[id]
	if !ok {
		return domain.ExternalProvider{}, domain.ErrNotFound
	}
	return p, nil
}

func (f *fakeRepos) SetProviderSignIn(_ context.Context, id string, off bool) (domain.ExternalProvider, error) {
	if err := f.err("SetProviderSignIn"); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, ok := f.ext.providers[id]
	if !ok {
		return domain.ExternalProvider{}, domain.ErrNotFound
	}
	p.SignInOff = off
	f.ext.providers[id] = p
	return p, nil
}

// signsIn is whether userID has a way in besides identity skipID and provider skipProvider, as the store checks it.
func (f *fakeRepos) signsIn(userID, skipID, skipProvider string) bool {
	if f.hasPassword(userID) || f.hasPasskey(userID) {
		return true
	}
	for _, i := range f.ext.identities {
		if i.UserID != userID || i.ID == skipID {
			continue
		}
		for _, p := range f.ext.providers {
			if p.Issuer == i.Issuer && p.ID != skipProvider {
				return true
			}
		}
	}
	return false
}

func (f *fakeRepos) hasPassword(userID string) bool {
	u, err := f.GetUser(context.Background(), userID)
	return err == nil && u.PasswordHash != ""
}

func (f *fakeRepos) hasPasskey(userID string) bool {
	ps, _ := f.ListPasskeys(context.Background(), userID)
	return len(ps) > 0
}

func (f *fakeRepos) DeleteProvider(_ context.Context, id string) (domain.ExternalProvider, error) {
	if err := f.err("DeleteProvider"); err != nil {
		return domain.ExternalProvider{}, err
	}
	p, ok := f.ext.providers[id]
	if !ok {
		return domain.ExternalProvider{}, domain.ErrNotFound
	}
	for _, i := range f.ext.identities {
		if i.Issuer == p.Issuer && !f.signsIn(i.UserID, i.ID, p.ID) {
			return domain.ExternalProvider{}, domain.ErrConflict
		}
	}
	delete(f.ext.providers, id)
	return p, nil
}

func (f *fakeRepos) LinkIdentity(_ context.Context, i domain.ExternalIdentity) (domain.ExternalIdentity, error) {
	if err := f.err("LinkIdentity"); err != nil {
		return domain.ExternalIdentity{}, err
	}
	if f.ext.racing != nil {
		f.ext.racing()
	}
	if !slices.ContainsFunc(slices.Collect(maps.Values(f.ext.providers)), func(p domain.ExternalProvider) bool { return p.Issuer == i.Issuer }) {
		return domain.ExternalIdentity{}, domain.ErrProviderGone
	}
	for _, o := range f.ext.identities {
		if o.Issuer == i.Issuer && o.Subject == i.Subject {
			return domain.ExternalIdentity{}, domain.ErrConflict
		}
	}
	i.ID, i.CreatedAt = ids.New(), f.now()
	f.ext.identities[i.ID] = i
	return i, nil
}

func (f *fakeRepos) GetIdentity(_ context.Context, issuer, subject string) (domain.ExternalIdentity, error) {
	if err := f.err("GetIdentity"); err != nil {
		return domain.ExternalIdentity{}, err
	}
	for _, i := range f.ext.identities {
		if i.Issuer == issuer && i.Subject == subject {
			return i, nil
		}
	}
	return domain.ExternalIdentity{}, domain.ErrNotFound
}

func (f *fakeRepos) ListIdentities(_ context.Context, userID string) ([]domain.ExternalIdentity, error) {
	var out []domain.ExternalIdentity
	for _, i := range f.ext.identities {
		if i.UserID == userID {
			out = append(out, i)
		}
	}
	slices.SortFunc(out, func(a, b domain.ExternalIdentity) int { return strings.Compare(a.ID, b.ID) })
	return out, f.err("ListIdentities")
}

func (f *fakeRepos) IdentityUsed(_ context.Context, id, email string, at time.Time) error {
	i, ok := f.ext.identities[id]
	if !ok {
		return domain.ErrNotFound
	}
	i.Email, i.LastUsedAt = email, &at
	f.ext.identities[id] = i
	return f.err("IdentityUsed")
}

func (f *fakeRepos) UnlinkIdentity(_ context.Context, userID, id string) (domain.ExternalIdentity, error) {
	if err := f.err("UnlinkIdentity"); err != nil {
		return domain.ExternalIdentity{}, err
	}
	i, ok := f.ext.identities[id]
	if !ok || i.UserID != userID {
		return domain.ExternalIdentity{}, domain.ErrNotFound
	}
	if !f.signsIn(userID, id, "") {
		return domain.ExternalIdentity{}, domain.ErrConflict
	}
	delete(f.ext.identities, id)
	return i, nil
}

func (f *fakeRepos) CreateExternalUser(ctx context.Context, u domain.User, i domain.ExternalIdentity) (domain.User, error) {
	if f.ext.racing != nil {
		f.ext.racing()
	}
	if _, err := f.GetIdentity(ctx, i.Issuer, i.Subject); err == nil {
		return domain.User{}, domain.ErrConflict
	}
	u.PasswordHash, u.Groups = "", nil
	created, err := f.CreateUser(ctx, u)
	if err != nil {
		return domain.User{}, err
	}
	i.UserID = created.ID
	if _, err = f.LinkIdentity(ctx, i); err != nil {
		f.Forget(created.ID) // the store's transaction
		return domain.User{}, err
	}
	return created, nil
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
