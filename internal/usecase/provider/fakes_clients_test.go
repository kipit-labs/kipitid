package provider

import (
	"context"
	"maps"
	"slices"
	"strings"
	"time"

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
	c.CreatedAt = old.CreatedAt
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

func (f *fakeRepos) ListThemed(context.Context) ([]string, error) {
	return f.themed, f.err("ListThemed")
}

func (f *fakeRepos) SetThemed(_ context.Context, id string, on bool) error {
	if err := f.err("SetThemed"); err != nil {
		return err
	}
	f.themed = slices.DeleteFunc(f.themed, func(t string) bool { return t == id })
	if on {
		f.themed = append(f.themed, id)
	}
	return nil
}

func (f *fakeRepos) ListAppCalls(context.Context) ([]domain.AppCall, error) {
	return f.calls, f.err("ListAppCalls")
}

func (f *fakeRepos) SetAppCall(ctx context.Context, c domain.AppCall) error {
	if err := f.err("SetAppCall"); err != nil {
		return err
	}
	_ = f.DeleteAppCall(ctx, c.Caller, c.Callee)
	f.calls = append(f.calls, c)
	return nil
}

func (f *fakeRepos) DeleteAppCall(_ context.Context, caller, callee string) error {
	f.calls = slices.DeleteFunc(f.calls, func(c domain.AppCall) bool { return c.Caller == caller && c.Callee == callee })
	return f.err("DeleteAppCall")
}

type fakeLogo struct {
	png  []byte
	hash string
}

func (f *fakeRepos) ListClientLogos(context.Context) (map[string]string, error) {
	out := map[string]string{}
	for id, l := range f.logos {
		out[id] = l.hash
	}
	return out, f.err("ListClientLogos")
}

func (f *fakeRepos) GetClientLogo(_ context.Context, id string) ([]byte, string, error) {
	if err := f.err("GetClientLogo"); err != nil {
		return nil, "", err
	}
	l, ok := f.logos[id]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return l.png, l.hash, nil
}

func (f *fakeRepos) SetClientLogo(_ context.Context, id string, png []byte, hash string) error {
	if err := f.err("SetClientLogo"); err != nil {
		return err
	}
	delete(f.logos, id)
	if len(png) > 0 {
		f.logos[id] = fakeLogo{png, hash}
	}
	return nil
}

func (f *fakeRepos) ListSharedGroups(context.Context) ([]domain.SharedGroup, error) {
	if err := f.err("ListSharedGroups"); err != nil {
		return nil, err
	}
	var out []domain.SharedGroup
	for _, name := range slices.Sorted(maps.Keys(f.shared)) {
		out = append(out, f.shared[name])
	}
	return out, nil
}

func (f *fakeRepos) CreateSharedGroup(_ context.Context, name string, at time.Time) error {
	if err := f.err("CreateSharedGroup"); err != nil {
		return err
	}
	if _, ok := f.shared[name]; ok {
		return domain.ErrConflict
	}
	f.shared[name] = domain.SharedGroup{Name: name, CreatedAt: at}
	return nil
}

func (f *fakeRepos) DeleteSharedGroup(_ context.Context, name string) error {
	if err := f.err("DeleteSharedGroup"); err != nil {
		return err
	}
	if _, ok := f.shared[name]; !ok {
		return domain.ErrNotFound
	}
	delete(f.shared, name)
	return nil
}
