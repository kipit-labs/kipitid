package people

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

func newTestService(repos *fakeRepos, clients ...domain.OIDCClient) (*Service, *fakePoker) {
	p := &fakePoker{pokes: make(chan string, 10)}
	list := func(context.Context) ([]domain.OIDCClient, error) { return clients, nil }
	return NewService(repos, Options{Clients: list, Poker: p, Now: func() time.Time { return t0 }, Log: discard,
		PokeTimeout: 10 * time.Millisecond}), p
}

// An app acts as one of its users: friend requests follow social's rules, and nobody acts as an unknown or banned user.
func TestFriendships(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	ana, bo := repos.addUser("ana", "Ana"), repos.addUser("bo", "Bo")
	repos.addUser("cy", "Cy")
	repos.ban("cy")
	s, _ := newTestService(repos)

	for _, c := range []struct {
		name     string
		from, to string
		want     error
	}{
		{"unknown", "nobody", bo.ID, ErrUnknownUser},
		{"banned", "cy", bo.ID, ErrUserBanned},
		{"self", ana.ID, ana.ID, social.ErrSelfFriend},
		{"to nobody", ana.ID, "nobody", domain.ErrNotFound},
	} {
		if _, err := s.AddFriend(ctx, c.from, c.to); !domain.IsKind(err, c.want) {
			t.Errorf("%s: AddFriend = %v, want %v", c.name, err, c.want)
		}
	}
	if err := s.AcceptFriend(ctx, bo.ID, ana.ID); !domain.IsKind(err, domain.ErrNotFound) {
		t.Errorf("accept with no request = %v", err)
	}
	if rel, err := s.AddFriend(ctx, ana.ID, bo.ID); err != nil || rel != social.RelationOutgoing {
		t.Fatalf("request = %q, %v", rel, err)
	}
	if err := s.AcceptFriend(ctx, ana.ID, bo.ID); !domain.IsKind(err, domain.ErrNotFound) {
		t.Errorf("accepting one's own request = %v", err)
	}
	if err := s.AcceptFriend(ctx, bo.ID, ana.ID); err != nil {
		t.Fatal(err)
	}
	if f, _ := repos.GetFriendship(ctx, ana.ID, bo.ID); !f.Accepted {
		t.Errorf("not accepted: %+v", f)
	}
	if err := s.RemoveFriend(ctx, "cy", ana.ID); !errors.Is(err, ErrUserBanned) {
		t.Errorf("remove as banned = %v", err)
	}
	if err := s.RemoveFriend(ctx, bo.ID, ana.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.AcceptFriend(ctx, "nobody", ana.ID); !errors.Is(err, ErrUnknownUser) {
		t.Errorf("accept as nobody = %v", err)
	}
	repos.fail = errStorage
	if _, err := s.AddFriend(ctx, ana.ID, bo.ID); !errors.Is(err, errStorage) {
		t.Errorf("storage failing = %v", err)
	}
}

// Importing an app's friendships merges them, all or nothing: accepted wins over pending, a pair pending both ways is
// accepted, and pairs with someone kipitid doesn't know, or banned, are skipped. More than MaxImport is refused.
func TestImport(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy", "di", "ed", "flo", "gus"} {
		repos.addUser(id, id)
	}
	repos.ban("gus")
	s, _ := newTestService(repos)
	if _, err := s.Import(ctx, "fit", make([]social.Friendship, MaxImport+1), nil, nil, ""); !errors.Is(err, ErrImportTooLarge) || repos.atomic != 0 {
		t.Fatalf("too many = %v", err)
	}
	for _, f := range []social.Friendship{
		{RequesterID: "ana", AddresseeID: "bo"},                 // pending at kipitid, accepted in the app
		{RequesterID: "cy", AddresseeID: "di"},                  // pending at kipitid, the other way in the app
		{RequesterID: "ed", AddresseeID: "flo", Accepted: true}, // accepted at kipitid, pending in the app
	} {
		if err := repos.CreateFriendship(ctx, social.Friendship{RequesterID: f.RequesterID, AddresseeID: f.AddresseeID, CreatedAt: t0}); err != nil {
			t.Fatal(err)
		}
		if f.Accepted {
			_ = repos.AcceptFriendship(ctx, f.RequesterID, f.AddresseeID, t0)
		}
	}
	n, err := s.Import(ctx, "fit", []social.Friendship{
		{RequesterID: "ana", AddresseeID: "bo", Accepted: true},
		{RequesterID: "di", AddresseeID: "cy"},
		{RequesterID: "flo", AddresseeID: "ed"},
		{RequesterID: "ana", AddresseeID: "cy"},                  // new, pending
		{RequesterID: "bo", AddresseeID: "di", Accepted: true},   // new, accepted
		{RequesterID: "ana", AddresseeID: "nobody"},              // unknown
		{RequesterID: "ana", AddresseeID: "ana", Accepted: true}, // self
		{RequesterID: "cy", AddresseeID: "ana"},                  // the other way round of one just imported: both ways
		{RequesterID: "gus", AddresseeID: "ana", Accepted: true}, // banned
		{RequesterID: "ana", AddresseeID: "gus", Accepted: true}, // banned the other way
	}, nil, nil, "")
	if err != nil || n != 5 || repos.atomic != 1 {
		t.Fatalf("Import = %d, %v", n, err)
	}
	for _, c := range []struct {
		a, b      string
		requester string
		accepted  bool
	}{
		{"ana", "bo", "ana", true}, {"cy", "di", "cy", true}, {"ed", "flo", "ed", true},
		{"ana", "cy", "ana", true}, {"bo", "di", "bo", true},
	} {
		f, err := repos.GetFriendship(ctx, c.a, c.b)
		if err != nil || f.RequesterID != c.requester || f.Accepted != c.accepted {
			t.Errorf("%s-%s = %+v, %v", c.a, c.b, f, err)
		}
	}
	if _, err := repos.GetFriendship(ctx, "ana", "gus"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("a banned user's friendship imported: %v", err)
	}
	repos.fail = errStorage
	if _, err := s.Import(ctx, "fit", []social.Friendship{{RequesterID: "ana", AddresseeID: "bo"}}, nil, nil, ""); !errors.Is(err, errStorage) {
		t.Errorf("storage failing = %v", err)
	}
}

// An app imports a user's friendships once: a pair both of whose users it already imported is kipitid's since, so
// an app importing its stale copy again (a retried first sync, a lost cursor) brings back nothing removed. A newly
// linked user's pairs still go in; so do another app's first import's, the documented merge.
func TestImportOnce(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy", "gus"} {
		repos.addUser(id, id)
	}
	repos.ban("gus")
	s, _ := newTestService(repos)
	ab := []social.Friendship{{RequesterID: "ana", AddresseeID: "bo", Accepted: true}}
	if n, err := s.Import(ctx, "fit", ab, nil, []string{"ana", "bo", "nobody", "gus"}, ""); n != 1 || err != nil {
		t.Fatalf("first import = %d, %v", n, err)
	}
	if got := repos.imported["fit"]; len(got) != 2 || !got["ana"] || !got["bo"] {
		t.Errorf("recorded %v", got)
	}
	if err := s.RemoveFriend(ctx, "ana", "bo"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Import(ctx, "fit", ab, nil, []string{"ana", "bo"}, ""); n != 0 || err != nil {
		t.Errorf("again = %d, %v", n, err)
	}
	if _, err := repos.GetFriendship(ctx, "ana", "bo"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("brought back: %v", err)
	}
	// Bo just linked an account of the app's own: his pairs are new to kipitid.
	if n, err := s.Import(ctx, "fit", ab, nil, []string{"bo"}, "bo"); n != 1 || err != nil {
		t.Errorf("Bo linked = %d, %v", n, err)
	}
	if n, err := s.Import(ctx, "fit", []social.Friendship{{RequesterID: "cy", AddresseeID: "ana"}, {RequesterID: "bo", AddresseeID: "ana"}},
		nil, []string{"cy"}, ""); n != 1 || err != nil || !repos.imported["fit"]["cy"] {
		t.Errorf("cy linked = %d, %v", n, err)
	}
	if err := s.RemoveFriend(ctx, "ana", "bo"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Import(ctx, "trek", ab, nil, nil, ""); n != 1 || err != nil {
		t.Errorf("another app's = %d, %v", n, err)
	}
	repos.importsFail = errStorage
	if _, err := s.Import(ctx, "fit", ab, nil, nil, ""); !errors.Is(err, errStorage) {
		t.Errorf("the record failing = %v", err)
	}
	repos.fail = errStorage
	if _, err := s.Import(ctx, "fit", nil, nil, []string{"ana"}, ""); !errors.Is(err, errStorage) {
		t.Errorf("storage failing = %v", err)
	}
}

// A cursor kipitid no longer has is gone, and one it never had too: that app takes a snapshot, and only it. An app
// can't start a new epoch (every app would snapshot): only the operator can (kipitid epoch new). Events older than 30
// days are pruned on the way.
func TestChanges(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	s, _ := newTestService(repos, domain.OIDCClient{ID: "trek"})
	// Reading prunes nothing: the log is pruned on a timer, pulled or not (Run), so an app's pull never writes.
	if ch, err := s.Changes(ctx, "trek", 7, Aware{}); err != nil || ch.Cursor != 7 || !repos.pruned.IsZero() {
		t.Fatalf("changes = %+v, %v; pruned before %v", ch, err, repos.pruned)
	}
	repos.changesErr = domain.ErrCursorPruned
	if _, err := s.Changes(ctx, "trek", 7, Aware{}); !errors.Is(err, ErrCursorGone) || repos.epochs != 0 {
		t.Errorf("pruned cursor = %v, %d new epochs", err, repos.epochs)
	}
	repos.changesErr = domain.ErrCursorUnknown
	if _, err := s.Changes(ctx, "trek", 7, Aware{}); !errors.Is(err, ErrCursorGone) || repos.epochs != 0 {
		t.Errorf("unknown cursor = %v, %d new epochs", err, repos.epochs)
	}
	if snap, err := s.Snapshot(ctx, "trek", Aware{}); err != nil || snap.Epoch != "e" {
		t.Errorf("snapshot = %+v, %v", snap, err)
	}
	repos.changesErr = errStorage
	if _, err := s.Changes(ctx, "trek", 7, Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("storage failing = %v", err)
	}
	repos.fail = errStorage
	if _, err := s.Snapshot(ctx, "trek", Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("snapshot, storage failing = %v", err)
	}
}

// Every app with a poke URL is poked at start and after each change, not after a request that changed nothing; an
// app that doesn't answer is given up on at the deadline and holds no one else up.
func TestPokes(t *testing.T) {
	repos := newFakeRepos()
	s, p := newTestService(repos, domain.OIDCClient{ID: "trek", Poke: "http://trek/poke"}, domain.OIDCClient{ID: "quiet"},
		domain.OIDCClient{ID: "stuck", Poke: "http://stuck/poke"})
	p.stall = "http://stuck/poke"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	poked := map[string]int{}
	await := func(what string, url string, n int) {
		t.Helper()
		for poked[url] < n {
			select {
			case u := <-p.pokes:
				poked[u]++
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: pokes %v, want %d of %s", what, poked, n, url)
			}
		}
	}
	await("at start", "http://trek/poke", 1)
	await("at start", "http://stuck/poke", 1)
	s.Kick() // nothing changed
	repos.write()
	s.Kick()
	await("after a change", "http://trek/poke", 2)
	// The stuck app's first poke ran out: it is poked again.
	await("after a change", "http://stuck/poke", 2)
	cancel()
	<-done
	if len(poked) != 2 {
		t.Errorf("pokes %v", poked)
	}
}

// An app connected while kipitid runs is poked when it shows up, without waiting for a change; a deleted one, or one
// whose poke URL moved, is poked no more at its old URL.
func TestPokesFollowTheApps(t *testing.T) {
	repos := newFakeRepos()
	var mu sync.Mutex
	clients := []domain.OIDCClient{{ID: "trek", Poke: "http://trek/poke"}}
	p := &fakePoker{pokes: make(chan string, 10)}
	s := NewService(repos, Options{Poker: p, Now: func() time.Time { return t0 }, Log: discard, PokeTimeout: 10 * time.Millisecond,
		Clients: func(context.Context) ([]domain.OIDCClient, error) {
			mu.Lock()
			defer mu.Unlock()
			return slices.Clone(clients), nil
		}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	next := func(what, want string) {
		t.Helper()
		select {
		case u := <-p.pokes:
			if u != want {
				t.Fatalf("%s: poked %s, want %s", what, u, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no poke of %s", what, want)
		}
	}
	next("at start", "http://trek/poke")

	mu.Lock()
	clients = []domain.OIDCClient{{ID: "chat", Poke: "https://chat.example.com/api/kipitid/poke"}}
	mu.Unlock()
	s.Kick() // the log didn't move: only the new app is poked
	next("connected", "https://chat.example.com/api/kipitid/poke")

	repos.write()
	s.Kick()
	next("after a change", "https://chat.example.com/api/kipitid/poke")
	cancel()
	<-done
	// trek's queue stopped before the change was poked to every app: nothing of it can be on its way.
	for len(p.pokes) > 0 {
		if u := <-p.pokes; u == "http://trek/poke" {
			t.Errorf("poked %s, deleted", u)
		}
	}
}

// The log is pruned of what is past Retention at start and then every PruneEvery, whether apps pull or not; a
// failure is logged and the next tick tries again.
func TestPrunes(t *testing.T) {
	repos := newFakeRepos()
	repos.fail, repos.prunes = errStorage, make(chan time.Time)
	s := NewService(repos, Options{Now: func() time.Time { return t0 }, Log: discard, PruneEvery: time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	for range 3 {
		select {
		case before := <-repos.prunes:
			if !before.Equal(t0.Add(-Retention)) {
				t.Fatalf("pruned before %v", before)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("not pruned")
		}
	}
}

// A log the poker can't read is logged, and pokes resume once it can.
func TestPokesSurviveStorageFailures(t *testing.T) {
	repos := newFakeRepos()
	repos.fail = errStorage
	s, p := newTestService(repos, domain.OIDCClient{ID: "trek", Poke: "http://trek/poke"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	s.Kick()
	repos.mu.Lock()
	repos.fail = nil
	repos.mu.Unlock()
	s.Kick()
	select {
	case <-p.pokes:
	case <-time.After(5 * time.Second):
		t.Fatal("no poke once the log reads again")
	}
}

// A friendship the store fails to read or write fails the whole import, rolled back.
func TestImportStorageFails(t *testing.T) {
	ctx := context.Background()
	for _, method := range []string{"get", "create"} {
		t.Run(method, func(t *testing.T) {
			repos := newFakeRepos()
			repos.addUser("ana", "ana")
			repos.addUser("bo", "bo")
			s, _ := newTestService(repos)
			down := errors.New("store down")
			repos.pairsFail = map[string]error{method: down}
			n, err := s.Import(ctx, "fit", []social.Friendship{{RequesterID: "ana", AddresseeID: "bo"}}, nil, nil, "")
			if !errors.Is(err, down) || n != 0 || !errors.Is(repos.rolledBack, down) {
				t.Errorf("import = %d, %v, rolled back on %v", n, err, repos.rolledBack)
			}
		})
	}
}
