package provider

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

var errStorage = errors.New("storage down")

// fakeRepos keeps everything in memory, like the SQLite store: a request completes once, gets one code, and its
// code is consumed once.
type fakeRepos struct {
	users    map[string]domain.User
	sessions map[string]domain.Session // the live ones, by id
	requests map[string]domain.AuthRequest
	keys     []domain.SigningKey     // newest first
	grants   map[string]domain.Grant // by user and client
	clients  map[string]domain.OIDCClient
	shared   map[string]domain.SharedGroup
	themed   []string
	calls    []domain.AppCall
	logos    map[string]fakeLogo
	refresh  map[string]domain.RefreshToken // by hash
	audit    []domain.AuditEvent
	// fail makes the named method fail, to test storage errors.
	fail map[string]bool
}

func newFakeRepos() *fakeRepos {
	return &fakeRepos{users: map[string]domain.User{}, sessions: map[string]domain.Session{}, requests: map[string]domain.AuthRequest{}, grants: map[string]domain.Grant{},
		clients: map[string]domain.OIDCClient{}, shared: map[string]domain.SharedGroup{}, logos: map[string]fakeLogo{}, refresh: map[string]domain.RefreshToken{}, fail: map[string]bool{}}
}

func (f *fakeRepos) err(method string) error {
	if f.fail[method] {
		return errStorage
	}
	return nil
}

func (f *fakeRepos) GetUser(_ context.Context, id string) (domain.User, error) {
	if err := f.err("GetUser"); err != nil {
		return domain.User{}, err
	}
	u, ok := f.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *fakeRepos) GetSessionByID(_ context.Context, id string) (domain.Session, error) {
	if err := f.err("GetSessionByID"); err != nil {
		return domain.Session{}, err
	}
	sess, ok := f.sessions[id]
	if !ok {
		return domain.Session{}, domain.ErrNotFound
	}
	return sess, nil
}

func (f *fakeRepos) CreateAuthRequest(_ context.Context, r domain.AuthRequest) error {
	if err := f.err("CreateAuthRequest"); err != nil {
		return err
	}
	f.requests[r.ID] = r
	return nil
}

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

func (f *fakeRepos) CompleteAuthRequest(_ context.Context, id, userID, sessionID string, at time.Time, amr []string) error {
	if err := f.err("CompleteAuthRequest"); err != nil {
		return err
	}
	r, ok := f.requests[id]
	if !ok || r.UserID != "" {
		return domain.ErrNotFound
	}
	r.UserID, r.SessionID, r.AuthTime, r.AMR = userID, sessionID, at, amr
	f.requests[id] = r
	return nil
}

func (f *fakeRepos) SaveAuthCode(_ context.Context, id, codeHash string, at time.Time) error {
	if err := f.err("SaveAuthCode"); err != nil {
		return err
	}
	r, ok := f.requests[id]
	if !ok || r.UserID == "" || r.CodeHash != "" {
		return domain.ErrNotFound
	}
	r.CodeHash, r.CodeAt = codeHash, at
	f.requests[id] = r
	return nil
}

func (f *fakeRepos) ConsumeAuthCode(_ context.Context, codeHash string) (domain.AuthRequest, error) {
	if err := f.err("ConsumeAuthCode"); err != nil {
		return domain.AuthRequest{}, err
	}
	for id, r := range f.requests {
		if r.CodeHash == codeHash {
			delete(f.requests, id)
			return r, nil
		}
	}
	return domain.AuthRequest{}, domain.ErrNotFound
}

func (f *fakeRepos) DeleteAuthRequest(_ context.Context, id string) error {
	delete(f.requests, id)
	return f.err("DeleteAuthRequest")
}

func (f *fakeRepos) CountAuthRequests(context.Context) (int, error) {
	return len(f.requests), f.err("CountAuthRequests")
}

func (f *fakeRepos) DeleteAuthRequestsBefore(_ context.Context, t time.Time) error {
	if err := f.err("DeleteAuthRequestsBefore"); err != nil {
		return err
	}
	for id, r := range f.requests {
		if r.CreatedAt.Before(t) {
			delete(f.requests, id)
		}
	}
	return nil
}

func (f *fakeRepos) CreateSigningKey(_ context.Context, k domain.SigningKey) error {
	if err := f.err("CreateSigningKey"); err != nil {
		return err
	}
	f.keys = slices.Insert(f.keys, 0, k)
	return nil
}

func (f *fakeRepos) ListSigningKeys(context.Context) ([]domain.SigningKey, error) {
	return slices.Clone(f.keys), f.err("ListSigningKeys")
}

func (f *fakeRepos) GetGrant(_ context.Context, userID, clientID string) (domain.Grant, error) {
	if err := f.err("GetGrant"); err != nil {
		return domain.Grant{}, err
	}
	g, ok := f.grants[userID+" "+clientID]
	if !ok {
		return domain.Grant{}, domain.ErrNotFound
	}
	return g, nil
}

func (f *fakeRepos) SaveGrant(_ context.Context, g domain.Grant) error {
	if err := f.err("SaveGrant"); err != nil {
		return err
	}
	f.grants[g.UserID+" "+g.ClientID] = g
	return nil
}

func (f *fakeRepos) ListGrants(_ context.Context, userID string) ([]domain.Grant, error) {
	var out []domain.Grant
	for _, g := range f.grants {
		if g.UserID == userID {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, b domain.Grant) int { return b.At.Compare(a.At) })
	return out, f.err("ListGrants")
}

func (f *fakeRepos) DeleteGrant(_ context.Context, userID, clientID string) error {
	if err := f.err("DeleteGrant"); err != nil {
		return err
	}
	if _, ok := f.grants[userID+" "+clientID]; !ok {
		return domain.ErrNotFound
	}
	delete(f.grants, userID+" "+clientID)
	maps.DeleteFunc(f.refresh, func(_ string, t domain.RefreshToken) bool { return t.UserID == userID && t.ClientID == clientID })
	return nil
}

func (f *fakeRepos) Record(_ context.Context, e domain.AuditEvent) error {
	if err := f.err("Record"); err != nil {
		return err
	}
	f.audit = append(f.audit, e)
	return nil
}

// fakeCrypt seals by prefixing a marker its "key" checks, so another key can't open it.
type fakeCrypt struct{ key string }

func (c fakeCrypt) Seal(plain []byte) ([]byte, error) {
	return append([]byte(c.key+":"), plain...), nil
}

func (c fakeCrypt) Open(sealed []byte) ([]byte, error) {
	plain, ok := bytes.CutPrefix(sealed, []byte(c.key+":"))
	if !ok {
		return nil, errors.New("wrong key")
	}
	return plain, nil
}

// clock is the service's time, moved by the tests.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

const secret = "0123456789abcdef0123456789abcdef"

var trek = domain.OIDCClient{ID: "trek", Secrets: []string{secret, "fedcba9876543210fedcba9876543210"},
	RedirectURIs: []string{"https://trek.example.com/cb"}}

func newService(t *testing.T) (*Service, *fakeRepos, *clock) {
	t.Helper()
	repos := newFakeRepos()
	c := &clock{t: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)}
	s := NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{trek}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.now = c.now
	repos.users["u1"] = domain.User{Account: accounts.Account{ID: "u1", Email: "ana@b.c", Name: "Ana", Username: "ana", Language: "fr", Groups: []string{"admin", "fit:admin", "trek:admin", "trekker:admin"}}, Unit: domain.UnitLb}
	repos.sessions["s1"] = domain.Session{ID: "s1", UserID: "u1"}
	return s, repos, c
}

func isErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
