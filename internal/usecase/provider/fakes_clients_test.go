package provider

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// The clients made in the panel, as the SQLite store keeps them.

func (f *fakeRepos) ListClients(context.Context) ([]domain.OIDCClient, error) {
	if err := f.err("ListClients"); err != nil {
		return nil, err
	}
	ids := slices.Sorted(maps.Keys(f.clients))
	out := make([]domain.OIDCClient, len(ids))
	for i, id := range ids {
		out[i] = f.clients[id]
	}
	return out, nil
}

func (f *fakeRepos) GetClient(_ context.Context, id string) (domain.OIDCClient, error) {
	if err := f.err("GetClient"); err != nil {
		return domain.OIDCClient{}, err
	}
	c, ok := f.clients[id]
	if !ok {
		return c, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeRepos) CreateClient(_ context.Context, c domain.OIDCClient) error {
	if err := f.err("CreateClient"); err != nil {
		return err
	}
	if _, ok := f.clients[c.ID]; ok {
		return domain.ErrConflict
	}
	c.Profile = "oidc"
	f.clients[c.ID] = c
	return nil
}

func (f *fakeRepos) UpdateClient(_ context.Context, c domain.OIDCClient) error {
	if err := f.err("UpdateClient"); err != nil {
		return err
	}
	old, ok := f.clients[c.ID]
	if !ok {
		return domain.ErrNotFound
	}
	c.Profile, c.CreatedAt = "oidc", old.CreatedAt
	f.clients[c.ID] = c
	return nil
}

func (f *fakeRepos) DeleteClient(_ context.Context, id string) error {
	if err := f.err("DeleteClient"); err != nil {
		return err
	}
	if _, ok := f.clients[id]; !ok {
		return domain.ErrNotFound
	}
	delete(f.clients, id)
	maps.DeleteFunc(f.grants, func(k string, _ domain.Grant) bool { return strings.HasSuffix(k, " "+id) })
	maps.DeleteFunc(f.requests, func(_ string, r domain.AuthRequest) bool { return r.ClientID == id })
	return nil
}
