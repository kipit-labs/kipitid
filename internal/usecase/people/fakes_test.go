package people

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
	"github.com/kipit-labs/kipitid/social/spaces"
	"github.com/kipit-labs/kipitid/social/spaces/spacestest"
)

// spaceStore names the store of spaces' own methods, which it has beside a social.Repo's.
type spaceStore interface {
	GetSpace(ctx context.Context, id string) (spaces.Space, error)
	PutSpace(ctx context.Context, s spaces.Space) error
	ChangeSpace(ctx context.Context, id string, change func(context.Context, *spaces.Space) error) error
	DeleteSpace(ctx context.Context, id string) error
}

// fakeRepos keeps people and friendships in socialtest's fake, accounts beside it, and an event log that answers
// what the test set.
type fakeRepos struct {
	*socialtest.Fake
	spaceStore
	mu     sync.Mutex
	users  map[string]domain.User
	seq    int64
	epochs int
	// changesErr is what Changes answers, once; pruned the last PruneEvents bound.
	changesErr error
	pruned     time.Time
	// prunes, if set, has each PruneEvents bound.
	prunes chan time.Time
	// atomic counts the Atomic calls; rolledBack is the last one's error.
	atomic     int
	rolledBack error
	fail       error
	// imported are the users whose friendships each app imported; importsFail fails reading them.
	imported    map[string]map[string]bool
	importsFail error
	// pairsFail fails reading (get) or writing (create) friendships, or reading blocks (blocks).
	pairsFail map[string]error
	// snap and events are what Snapshot and Changes answer; groups who is in what, groupsFail fails reading it.
	snap       domain.Snapshot
	events     []domain.Event
	groups     map[string][]string
	groupsFail error
}

func (f *fakeRepos) GetFriendship(ctx context.Context, a, b string) (social.Friendship, error) {
	if err := f.pairsFail["get"]; err != nil {
		return social.Friendship{}, err
	}
	return f.Fake.GetFriendship(ctx, a, b)
}

func (f *fakeRepos) CreateFriendship(ctx context.Context, fr social.Friendship) error {
	if err := f.pairsFail["create"]; err != nil {
		return err
	}
	return f.Fake.CreateFriendship(ctx, fr)
}

func (f *fakeRepos) BlocksBetween(ctx context.Context, a, b string) (bool, bool, error) {
	if err := f.pairsFail["blocks"]; err != nil {
		return false, false, err
	}
	return f.Fake.BlocksBetween(ctx, a, b)
}

func newFakeRepos() *fakeRepos {
	friends := socialtest.NewFake()
	return &fakeRepos{Fake: friends, spaceStore: spacestest.NewFake(friends), users: map[string]domain.User{}, imported: map[string]map[string]bool{}}
}

func (f *fakeRepos) addUser(id, name string) domain.User {
	u := domain.User{Account: accounts.Account{ID: id, Name: name, Email: id + "@kipitid.test"}, Unit: domain.UnitKg, Visibility: "friends"}
	f.users[id] = u
	f.AddPersonWithID(id, name, u.Visibility)
	return u
}

func (f *fakeRepos) ban(id string) {
	u := f.users[id]
	u.BannedAt = &t0
	f.users[id] = u
}

// Atomic runs fn, and keeps the error it rolled back on.
func (f *fakeRepos) Atomic(ctx context.Context, fn func(context.Context) error) error {
	f.atomic++
	f.rolledBack = fn(ctx)
	return f.rolledBack
}

func (f *fakeRepos) ImportedUsers(_ context.Context, clientID string) (map[string]bool, error) {
	return f.imported[clientID], f.importsFail
}

func (f *fakeRepos) MarkImported(_ context.Context, clientID string, ids []string) error {
	if f.imported[clientID] == nil {
		f.imported[clientID] = map[string]bool{}
	}
	for _, id := range ids {
		f.imported[clientID][id] = true
	}
	return f.fail
}

func (f *fakeRepos) GetUser(_ context.Context, id string) (domain.User, error) {
	u, ok := f.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, f.fail
}

func (f *fakeRepos) GetPerson(ctx context.Context, id string) (social.Person, social.Visibility, error) {
	if f.fail != nil {
		return social.Person{}, "", f.fail
	}
	return f.Fake.GetPerson(ctx, id)
}

func (f *fakeRepos) Changes(_ context.Context, after int64, _ int) (domain.Changes, error) {
	err := f.changesErr
	f.changesErr = nil
	return domain.Changes{Epoch: "e", Cursor: after, Events: slices.Clone(f.events)}, err
}

func (f *fakeRepos) Snapshot(context.Context) (domain.Snapshot, error) {
	return domain.Snapshot{Epoch: "e", Cursor: f.seq, Users: slices.Clone(f.snap.Users), Friendships: slices.Clone(f.snap.Friendships),
		Blocks: slices.Clone(f.snap.Blocks), Spaces: slices.Clone(f.snap.Spaces),
		Deleted: f.snap.Deleted, DeletedSpaces: f.snap.DeletedSpaces}, f.fail
}

func (f *fakeRepos) GroupMembers(context.Context) (map[string][]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.groups), f.groupsFail
}

func (f *fakeRepos) setGroups(id string, groups ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.groups == nil {
		f.groups = map[string][]string{}
	}
	f.groups[id] = groups
}

func (f *fakeRepos) LatestSeq(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.seq, f.fail
}

// write stands for a change: the log moves on.
func (f *fakeRepos) write() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seq++
}

func (f *fakeRepos) PruneEvents(_ context.Context, before time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pruned = before
	if f.prunes != nil {
		f.prunes <- before
	}
	return f.fail
}

func (f *fakeRepos) NewEpoch(context.Context) error {
	f.epochs++
	return f.fail
}

// fakePoker sends each poke's URL on pokes as it starts; a URL in stall then waits for the poke's deadline.
type fakePoker struct {
	pokes chan string
	stall string
}

func (p *fakePoker) Poke(ctx context.Context, url string) error {
	p.pokes <- url
	if url == p.stall {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

var errStorage = errors.New("disk on fire")

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

var t0 = time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
