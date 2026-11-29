package client_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

type syncEnv struct {
	k    *fakeKipitid
	app  *copyApp
	repo *socialtest.Fake
	c    *client.Client
	p    *client.Puller
}

func newSyncEnv(t *testing.T) *syncEnv {
	k := newFakeKipitid(t)
	repo := socialtest.NewFake()
	app := &copyApp{repo: repo, add: repo.AddPersonWithID, users: map[string]client.User{}}
	c := client.New(client.Config{Issuer: k.URL, ClientID: clientID, ClientSecret: secret, AppURL: "http://app.test"}, &fakeApp{})
	return &syncEnv{k: k, app: app, repo: repo, c: c, p: c.Puller(app, failRepo{repo, app})}
}

func (e *syncEnv) sync(t *testing.T) {
	t.Helper()
	if err := e.p.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// friendship is the app's friendship between subjects a and b, as "a>b" (a asked b), "a>b+" once accepted, or "".
func (e *syncEnv) friendship(a, b string) string {
	f, err := e.repo.GetFriendship(context.Background(), "app-"+a, "app-"+b)
	if err != nil {
		return ""
	}
	s := strings.TrimPrefix(f.RequesterID, "app-") + ">" + strings.TrimPrefix(f.AddresseeID, "app-")
	if f.Accepted {
		s += "+"
	}
	return s
}

func user(subject, name string) client.User {
	return client.User{Subject: subject, Name: name, Unit: "kg", Visibility: social.VisibilityFriends}
}

func accepted(a, b string) client.Friendship {
	at := t0.Add(time.Hour)
	return client.Friendship{Requester: a, Addressee: b, Accepted: true, CreatedAt: t0, AcceptedAt: &at}
}

// The first sync takes a snapshot; the next ones apply the changes after the cursor, page by page, kinds the app
// doesn't know aside.
func TestSyncSnapshotThenChanges(t *testing.T) {
	e := newSyncEnv(t)
	e.k.setUser(user("ana", "Ana"))
	e.k.setUser(user("bo", "Bo"))
	e.k.setFriendship(accepted("ana", "bo"))
	e.sync(t)
	if len(e.app.users) != 2 || e.friendship("ana", "bo") != "ana>bo+" || e.app.cursor != (client.Cursor{Epoch: "e1", Seq: 3}) {
		t.Fatalf("after the snapshot: %+v, %q, %+v", e.app.users, e.friendship("ana", "bo"), e.app.cursor)
	}
	if cs, _ := e.repo.ListConnections(context.Background(), "app-ana"); len(cs) != 1 || !cs[0].Since.Equal(t0.Add(time.Hour)) {
		t.Errorf("accepted at %+v", cs)
	}

	e.k.setUser(user("cy", "Cy"))
	e.k.setUser(user("ana", "Ana B"))
	e.k.setFriendship(client.Friendship{Requester: "bo", Addressee: "cy", CreatedAt: t0})
	e.k.deleteFriendship("ana", "bo")
	e.k.raw(client.EventUserBanned, "bo")
	e.k.raw(client.EventSessionsRevoked, "ana")
	e.k.raw("user.frobbed", "ana")
	e.k.setFriendship(client.Friendship{Requester: "ana", Addressee: "nobody", CreatedAt: t0}) // someone the app hasn't
	e.k.deleteFriendship("cy", "nobody")
	e.k.deleteUser("cy")
	e.sync(t)
	if e.app.users["ana"].Name != "Ana B" || e.friendship("ana", "bo") != "" || e.friendship("bo", "cy") != "" || e.app.users["cy"].Subject != "" {
		t.Errorf("after the changes: %+v, ana-bo %q, bo-cy %q", e.app.users, e.friendship("ana", "bo"), e.friendship("bo", "cy"))
	}
	// Sessions made before the ban or the sign-out end, at kipitid's time of it.
	if strings.Join(e.app.revoked, " ") != "bo@08:08 ana@08:09" || e.app.cursor.Seq != 13 {
		t.Errorf("revoked %v, cursor %+v", e.app.revoked, e.app.cursor)
	}
	if n := e.app.setCursors(); n < 6 { // one per page: changes are kept as they come
		t.Errorf("%d cursors set", n)
	}
}

// A snapshot signs out what the events would have: the banned (all their sessions), and the sessions made before a
// user's last sign-out everywhere. An app that missed the events misses no sign-out.
func TestSyncSnapshotRevokes(t *testing.T) {
	e := newSyncEnv(t)
	client.SetNow(e.c, func() time.Time { return t0.Add(2 * time.Hour) })
	out := t0.Add(time.Hour)
	ana, bo := user("ana", "Ana"), user("bo", "Bo")
	ana.SessionsRevokedAt, bo.Banned = &out, true
	e.k.setUser(ana)
	e.k.setUser(bo)
	e.k.setUser(user("cy", "Cy"))
	e.sync(t)
	slices.Sort(e.app.revoked)
	if got := strings.Join(e.app.revoked, " "); got != "ana@09:00 bo@10:00" {
		t.Errorf("revoked %s", got)
	}
}

// A friendship changes in place: accepted, the other way round, or back to a request.
func TestSyncFriendshipsChange(t *testing.T) {
	e := newSyncEnv(t)
	e.k.setUser(user("ana", "Ana"))
	e.k.setUser(user("bo", "Bo"))
	e.sync(t)
	for _, c := range []struct {
		f    client.Friendship
		want string
	}{
		{client.Friendship{Requester: "ana", Addressee: "bo", CreatedAt: t0}, "ana>bo"},
		{accepted("ana", "bo"), "ana>bo+"},
		{client.Friendship{Requester: "bo", Addressee: "ana", CreatedAt: t0}, "bo>ana"},
		{accepted("ana", "bo"), "ana>bo+"},
		{client.Friendship{Requester: "ana", Addressee: "bo", CreatedAt: t0}, "ana>bo"},
		{client.Friendship{Requester: "bo", Addressee: "ana", Accepted: true, CreatedAt: t0}, "bo>ana+"},
	} {
		e.k.setFriendship(c.f)
		e.sync(t)
		if got := e.friendship("ana", "bo"); got != c.want {
			t.Errorf("after %+v: %q, want %q", c.f, got, c.want)
		}
	}
}

// A new epoch (a restored kipitid) or a cursor kipitid no longer has means a snapshot, which deletes the people it
// names deleted and the friendships it doesn't hold: changed with no event the app saw.
func TestSyncSnapshotDeletes(t *testing.T) {
	for _, how := range []string{"epoch", "gone"} {
		t.Run(how, func(t *testing.T) {
			e := newSyncEnv(t)
			for _, s := range []string{"ana", "bo", "cy"} {
				e.k.setUser(user(s, s))
			}
			e.k.setFriendship(accepted("ana", "bo"))
			e.k.setFriendship(accepted("bo", "cy"))
			e.sync(t)
			lonely := "app-local" // a friendship with someone not on kipitid yet, waiting to be imported
			e.repo.AddPersonWithID(lonely, "Local", social.VisibilityFriends)
			_ = e.repo.CreateFriendship(context.Background(), social.Friendship{RequesterID: "app-ana", AddresseeID: lonely, CreatedAt: t0})
			change := func() {
				e.k.mu.Lock()
				delete(e.k.users, "cy")
				e.k.deleted = append(e.k.deleted, "cy")
				delete(e.k.friendships, [2]string{"bo", "cy"})
				delete(e.k.friendships, [2]string{"ana", "bo"})
				e.k.mu.Unlock()
				e.k.setUser(user("ana", "Ana again"))
			}
			if how == "epoch" {
				e.k.restore(change)
			} else {
				change()
				e.k.gone = true
			}
			e.sync(t)
			if _, ok := e.app.users["cy"]; ok || len(e.app.users) != 2 || e.app.users["ana"].Name != "Ana again" {
				t.Errorf("users %+v", e.app.users)
			}
			if e.friendship("ana", "bo") != "" || e.friendship("bo", "cy") != "" {
				t.Errorf("friendships left: %q %q", e.friendship("ana", "bo"), e.friendship("bo", "cy"))
			}
			if _, err := e.repo.GetFriendship(context.Background(), "app-ana", lonely); err != nil {
				t.Errorf("the local friendship went: %v", err)
			}
			if e.app.cursor.Epoch != e.k.epoch {
				t.Errorf("cursor %+v", e.app.cursor)
			}
		})
	}
}

// A snapshot deletes no one only missing from it: kipitid may be empty (a new database where the old one was) or
// restored from an old backup. The missing are signed out, and logged.
func TestSyncSnapshotDeletesOnlyTheDeleted(t *testing.T) {
	e := newSyncEnv(t)
	var logged bytes.Buffer
	e.p.Log = slog.New(slog.NewTextHandler(&logged, nil))
	client.SetNow(e.c, func() time.Time { return t0.Add(2 * time.Hour) })
	e.k.setUser(user("ana", "Ana"))
	e.k.setUser(user("bo", "Bo"))
	e.k.setFriendship(accepted("ana", "bo"))
	e.sync(t)
	e.k.restore(func() {
		e.k.mu.Lock()
		e.k.users, e.k.friendships = map[string]client.User{}, map[[2]string]client.Friendship{}
		e.k.mu.Unlock()
	})
	e.sync(t)
	if len(e.app.users) != 2 || strings.Join(e.app.revoked, " ") != "ana@10:00 bo@10:00" {
		t.Errorf("an empty kipitid: users %+v, revoked %v", e.app.users, e.app.revoked)
	}
	if !strings.Contains(logged.String(), "subject=ana") || !strings.Contains(logged.String(), "subject=bo") {
		t.Errorf("logged %q", logged.String())
	}
}

// A provider that isn't kipitid has no sync; kipitid down, or the app's storage failing, fails the sync.
func TestSyncFailures(t *testing.T) {
	e := newSyncEnv(t)
	ctx := context.Background()
	if ok, err := e.c.IsKipitid(ctx); !ok || err != nil {
		t.Errorf("IsKipitid = %v, %v", ok, err)
	}
	e.k.setUser(user("ana", "Ana"))
	e.k.status = http.StatusInternalServerError
	var apiErr *client.APIError
	if err := e.p.Sync(ctx); !errors.As(err, &apiErr) || apiErr.Status != http.StatusInternalServerError {
		t.Errorf("kipitid failing: %v", err)
	}
	e.k.status = 0
	e.app.failWith = errors.New("disk on fire")
	if err := e.p.Sync(ctx); !errors.Is(err, e.app.failWith) {
		t.Errorf("app failing: %v", err)
	}

	other := newSyncEnv(t)
	other.k.noChanges = true
	if ok, err := other.c.IsKipitid(ctx); ok || err != nil {
		t.Errorf("another provider: IsKipitid = %v, %v", ok, err)
	}
	if err := other.p.Sync(ctx); !errors.Is(err, client.ErrNotKipitid) {
		t.Errorf("another provider: Sync = %v", err)
	}
	down := client.New(client.Config{Issuer: "http://127.0.0.1:1", ClientID: clientID, ClientSecret: secret}, &fakeApp{})
	if _, err := down.IsKipitid(ctx); !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("down: IsKipitid = %v", err)
	}
	if _, err := down.AddFriend(ctx, "ana", "bo"); !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("down: AddFriend = %v", err)
	}
}

// Run syncs at start, then on each poke (and every 5 minutes), until its context ends; the poke handler answers at
// once.
// clock is a test's time, moved by hand.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// Pokes sync at most once a PokeEvery: anyone may poke, and a flood of them costs one pull a second. A poke too
// soon after a sync waits for the rest of it, and the pokes meanwhile add nothing.
func TestRunCoalescesPokes(t *testing.T) {
	e := newSyncEnv(t)
	clk := &clock{now: t0}
	client.SetNow(e.c, clk.Now)
	waits, fire := make(chan time.Duration, 10), make(chan time.Time)
	client.SetAfter(e.p, func(d time.Duration) <-chan time.Time { waits <- d; return fire })
	e.app.set = make(chan struct{}, 100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go e.p.Run(ctx, func(err error) { t.Error(err) })
	synced := func(what string) {
		t.Helper()
		select {
		case <-e.app.set:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: no sync", what)
		}
	}
	poke := func() { e.p.Poke(httptest.NewRecorder(), httptest.NewRequest("POST", client.PokePath, nil)) }
	synced("at start")
	synced("at start") // the snapshot, then the changes
	clk.advance(300 * time.Millisecond)
	poke()
	select {
	case d := <-waits:
		if d != 700*time.Millisecond {
			t.Errorf("waits %v", d)
		}
	case <-e.app.set:
		t.Fatal("a poke too soon synced at once")
	}
	for range 50 {
		poke()
	}
	if n := e.app.setCursors(); n != 2 {
		t.Fatalf("%d cursors set before the wait is over", n)
	}
	fire <- clk.Now() // the wait is over; the clock stays, so a poke Run reads late doesn't pull on its own
	synced("after the wait")
	select {
	case d := <-waits:
		t.Errorf("waits again %v: the pokes during the wait made another", d)
	default:
	}
	clk.advance(client.PokeEvery)
	poke()
	synced("a poke a second later")
}

func TestRunAndPoke(t *testing.T) {
	e := newSyncEnv(t)
	clk := &clock{now: t0}
	client.SetNow(e.c, clk.Now)
	e.k.setUser(user("ana", "Ana"))
	e.app.set = make(chan struct{}, 100)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	errs := make(chan error, 10)
	go func() {
		e.p.Run(ctx, func(err error) { errs <- err })
		close(done)
	}()
	waitCursors := func(n int) {
		t.Helper()
		for e.app.setCursors() < n {
			select {
			case <-e.app.set:
			case <-time.After(5 * time.Second):
				t.Fatalf("%d cursors set, want %d", e.app.setCursors(), n)
			}
		}
	}
	waitCursors(1)
	e.k.setUser(user("bo", "Bo"))
	clk.advance(client.PokeEvery)
	w := httptest.NewRecorder()
	e.p.Poke(w, httptest.NewRequest("POST", client.PokePath, nil))
	if w.Code != http.StatusAccepted {
		t.Errorf("poke: %d", w.Code)
	}
	waitCursors(2)
	e.k.mu.Lock()
	e.k.status = http.StatusInternalServerError
	e.k.mu.Unlock()
	clk.advance(client.PokeEvery)
	e.p.Poke(httptest.NewRecorder(), httptest.NewRequest("POST", client.PokePath, nil))
	select {
	case err := <-errs:
		var apiErr *client.APIError
		if !errors.As(err, &apiErr) {
			t.Errorf("error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no error reported")
	}
	cancel()
	<-done
}

// The writes go to kipitid as the user, and kipitid's refusals come back as social's errors where social has them.
func TestWrites(t *testing.T) {
	e := newSyncEnv(t)
	ctx := context.Background()
	if rel, err := e.c.AddFriend(ctx, "ana", "bo"); err != nil || rel != social.RelationOutgoing {
		t.Errorf("AddFriend = %q, %v", rel, err)
	}
	if err := e.c.RemoveFriend(ctx, "ana", "bo"); err != nil {
		t.Errorf("RemoveFriend = %v", err)
	}
	if err := e.c.AcceptFriend(ctx, "ana", "bo"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("AcceptFriend = %v", err)
	}
	name := "Ana B"
	if u, err := e.c.UpdateProfile(ctx, "ana", client.ProfileRequest{Name: &name}); err != nil || u.Name != "Ana B" || u.Subject != "ana" {
		t.Errorf("UpdateProfile = %+v, %v", u, err)
	}
	if n, err := e.c.ImportFriendships(ctx, []client.Friendship{{Requester: "ana", Addressee: "bo"}}); err != nil || n != 2 {
		t.Errorf("ImportFriendships = %d, %v", n, err)
	}
	for subject, want := range map[string]error{"self": social.ErrSelfFriend, "taken": social.ErrConflict} {
		if _, err := e.c.UpdateProfile(ctx, subject, client.ProfileRequest{}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", subject, err, want)
		}
	}
	var apiErr *client.APIError
	if _, err := e.c.UpdateProfile(ctx, "banned", client.ProfileRequest{}); !errors.As(err, &apiErr) || apiErr.Code != "user_banned" ||
		apiErr.Error() != "kipitid: user_banned!" {
		t.Errorf("banned: %v", err)
	}
	want := []string{
		`POST /api/v1/friendships {"from":"ana","to":"bo"}`,
		`DELETE /api/v1/friendships {"from":"ana","to":"bo"}`,
		`POST /api/v1/friendships/accept {"from":"ana","to":"bo"}`,
		`PATCH /api/v1/users/ana {"name":"Ana B"}`,
		`POST /api/v1/import/friendships {"friendships":[{"requester":"ana","addressee":"bo","accepted":false}]}`,
	}
	if got := strings.Join(e.k.writes[:5], "\n"); got != strings.Join(want, "\n") {
		t.Errorf("writes:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// Whatever the app's storage fails on, the sync stops with that error, its cursor saved no further than what it
// applied: the next sync goes on from there to the same copy. Each method fails in the changes or in a snapshot.
func TestSyncStorageFailures(t *testing.T) {
	for _, method := range []string{"UpsertUser", "DeleteUser", "RevokeSessions", "UserID", "Subjects", "Cursor", "SetCursor",
		"GetFriendship", "CreateFriendship", "AcceptFriendship", "DeleteFriendship", "ListConnections"} {
		t.Run(method, func(t *testing.T) {
			failed := 0
			for _, snapshot := range []bool{false, true} {
				e := newSyncEnv(t)
				for _, s := range []string{"ana", "bo", "cy"} {
					e.k.setUser(user(s, s))
				}
				e.k.setFriendship(client.Friendship{Requester: "ana", Addressee: "bo", CreatedAt: t0})
				e.k.setFriendship(client.Friendship{Requester: "bo", Addressee: "cy", CreatedAt: t0})
				e.k.setFriendship(client.Friendship{Requester: "ana", Addressee: "cy", CreatedAt: t0})
				e.sync(t)
				change := func() {
					e.k.setUser(user("ana", "Ana B"))
					e.k.setFriendship(accepted("ana", "bo"))
					e.k.setFriendship(client.Friendship{Requester: "cy", Addressee: "bo", CreatedAt: t0})
					e.k.deleteFriendship("ana", "cy")
					e.k.raw(client.EventSessionsRevoked, "bo")
					e.k.deleteUser("cy")
				}
				if snapshot {
					e.k.restore(change)
				} else {
					change()
				}
				e.app.failOn = method
				if err := e.p.Sync(context.Background()); errors.Is(err, errBoom) {
					failed++
				} else if err != nil {
					t.Errorf("snapshot %v: %v", snapshot, err)
				}
				e.app.failOn = ""
				e.sync(t)
				if _, ok := e.app.users["cy"]; ok || e.app.users["ana"].Name != "Ana B" || e.friendship("ana", "bo") != "ana>bo+" ||
					e.friendship("bo", "cy") != "" || e.friendship("ana", "cy") != "" {
					t.Errorf("snapshot %v, once synced again: %+v, ana-bo %q", snapshot, e.app.users, e.friendship("ana", "bo"))
				}
			}
			if failed == 0 {
				t.Errorf("%s never failed the sync", method)
			}
		})
	}
}

// kipitid starting a new epoch on every pull is an error, not a loop.
// The client trusts kipitid's answers no further than it must: the sync API on the issuer's own scheme and host
// (another one would get the app's secret), answers of a bounded size, and pages that move the cursor on.
func TestSyncDistrustsKipitid(t *testing.T) {
	ctx := context.Background()
	for _, at := range []string{"http://elsewhere.test/api/v1/changes", "https://%s/api/v1/changes", "%s/api/v1/changes"} {
		e := newSyncEnv(t)
		e.k.changesAt = strings.Replace(at, "%s", strings.TrimPrefix(e.k.URL, "http://"), 1)
		if ok, err := e.c.IsKipitid(ctx); ok || err == nil {
			t.Errorf("%s: IsKipitid = %v, %v", e.k.changesAt, ok, err)
		}
		if err := e.p.Sync(ctx); err == nil || errors.Is(err, client.ErrNotKipitid) {
			t.Errorf("%s: Sync = %v", e.k.changesAt, err)
		}
		if e.k.calls != 0 {
			t.Errorf("%s: %d calls", e.k.changesAt, e.k.calls)
		}
	}

	e := newSyncEnv(t)
	e.k.setUser(user("ana", strings.Repeat("A", 2000)))
	restore := client.SetMaxBody(1000)
	if err := e.p.Sync(ctx); !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("too big = %v", err)
	}
	restore()
	e.sync(t)

	e.k.stuck = true
	if err := e.p.Sync(ctx); err == nil || !strings.Contains(err.Error(), "cursor") {
		t.Errorf("stuck = %v", err)
	}
}

func TestSyncEpochsKeepChanging(t *testing.T) {
	e := newSyncEnv(t)
	e.k.flappy = true
	if err := e.p.Sync(context.Background()); err == nil || !strings.Contains(err.Error(), "epoch") {
		t.Errorf("Sync = %v", err)
	}
}
