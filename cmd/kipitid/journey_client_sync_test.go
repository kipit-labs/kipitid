package main

// The client module's sync, as an app runs it, against the real wire(): kipitid pokes the app, the puller pulls, and
// the app's friend buttons write through kipitid, and the profile comes from its account page.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// fitPeople is the app's copy of kipitid's people: its own ids ("fit-" and the subject), friendships in socialtest's
// fake store. The puller is its only writer; synced takes a value each time a sync saved its cursor.
type fitPeople struct {
	mu    sync.Mutex
	repo  *socialtest.Fake
	users map[string]kipitid.User
	// revoked are the subjects signed out, as subject/sid for one kipitid session's sign-ins.
	revoked []string
	// before is the time of the last revocation, by subject.
	before map[string]time.Time
	cursor kipitid.Cursor
	synced chan struct{}
}

func (p *fitPeople) UpsertUser(_ context.Context, u kipitid.User) error {
	p.users[u.Subject] = u
	p.repo.AddPersonWithID("fit-"+u.Subject, u.Name, u.Visibility)
	return nil
}

func (p *fitPeople) DeleteUser(_ context.Context, subject string) error {
	delete(p.users, subject)
	return nil
}

func (p *fitPeople) RevokeSessions(_ context.Context, subject, sid string, before time.Time) error {
	p.before[subject] = before
	if sid != "" {
		subject += "/" + sid
	}
	p.revoked = append(p.revoked, subject)
	return nil
}

func (p *fitPeople) UserID(_ context.Context, subject string) (string, error) {
	if _, ok := p.users[subject]; !ok {
		return "", social.ErrNotFound
	}
	return "fit-" + subject, nil
}

func (p *fitPeople) Subject(_ context.Context, id string) (string, error) {
	s, ok := strings.CutPrefix(id, "fit-")
	if _, known := p.users[s]; !ok || !known {
		return "", social.ErrNotFound
	}
	return s, nil
}

func (p *fitPeople) Subjects(context.Context) ([]string, error) {
	var out []string
	for s := range p.users {
		out = append(out, s)
	}
	return out, nil
}

func (p *fitPeople) Cursor(context.Context) (kipitid.Cursor, error) { return p.cursor, nil }

func (p *fitPeople) SetCursor(_ context.Context, c kipitid.Cursor) error {
	p.cursor = c
	p.synced <- struct{}{}
	return nil
}

// await waits for syncs until check holds of the app's copy, which it reads between syncs.
func (p *fitPeople) await(t *testing.T, what string, check func() bool) {
	t.Helper()
	for {
		p.mu.Lock()
		ok := check()
		p.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-p.synced:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: never synced so", what)
		}
	}
}

// locked keeps the app's copy still while a check reads it: the puller writes under the same lock.
type locked struct {
	*fitPeople
}

func (l locked) wrap(f func() error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return f()
}

func (l locked) UpsertUser(ctx context.Context, u kipitid.User) error {
	return l.wrap(func() error { return l.fitPeople.UpsertUser(ctx, u) })
}

func (l locked) DeleteUser(ctx context.Context, s string) error {
	return l.wrap(func() error { return l.fitPeople.DeleteUser(ctx, s) })
}

func (l locked) RevokeSessions(ctx context.Context, s, sid string, before time.Time) error {
	return l.wrap(func() error { return l.fitPeople.RevokeSessions(ctx, s, sid, before) })
}

// lockedRepo is the app's social.Repo, under the copy's lock too.
type lockedRepo struct {
	*socialtest.Fake
	mu *sync.Mutex
}

func (r lockedRepo) CreateFriendship(ctx context.Context, f social.Friendship) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Fake.CreateFriendship(ctx, f)
}

func (r lockedRepo) AcceptFriendship(ctx context.Context, a, b string, at time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Fake.AcceptFriendship(ctx, a, b, at)
}

func (r lockedRepo) DeleteFriendship(ctx context.Context, a, b string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Fake.DeleteFriendship(ctx, a, b)
}

func (r lockedRepo) CreateBlock(ctx context.Context, b social.Block) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Fake.CreateBlock(ctx, b)
}

func (r lockedRepo) DeleteBlock(ctx context.Context, blocker, blocked string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.Fake.DeleteBlock(ctx, blocker, blocked)
}

func newFitPeople() *fitPeople {
	return &fitPeople{repo: socialtest.NewFake(), users: map[string]kipitid.User{}, before: map[string]time.Time{},
		synced: make(chan struct{}, 1000)}
}

func TestJourneyClientSync(t *testing.T) {
	people := newFitPeople()
	var poked atomic.Pointer[kipitid.Puller] // kipitid pokes as it starts, before there is one
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+kipitid.PokePath, func(w http.ResponseWriter, r *http.Request) {
		if p := poked.Load(); p != nil {
			p.Poke(w, r)
		}
	})
	appSrv := httptest.NewServer(mux)
	t.Cleanup(appSrv.Close)

	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{{ID: "fit", Secrets: []string{appSecret}, RedirectURIs: []string{appSrv.URL + kipitid.CallbackPath},
			Poke: appSrv.URL + kipitid.PokePath}}
		cfg.SecretKey = secretKey
	})
	c := kipitid.New(kipitid.Config{Issuer: issuer, ClientID: "fit", ClientSecret: appSecret, AppURL: appSrv.URL,
		HTTPClient: &http.Client{Transport: app.transport()}}, &fitApp{})
	// Before anyone joins: kipitid pokes the app from then on.
	puller := c.Puller(locked{people}, lockedRepo{people.repo, &people.mu})
	poked.Store(puller)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if ok, err := c.IsKipitid(ctx); !ok || err != nil {
		t.Fatalf("IsKipitid = %v, %v", ok, err)
	}
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	anaID, boID := ana.me().ID, bo.me().ID

	go puller.Run(ctx, func(err error) { t.Errorf("sync: %v", err) })
	people.await(t, "the first sync", func() bool { return len(people.users) == 3 && people.users[anaID].Name == "Ana" })

	friends := func(a, b string) string {
		f, err := people.repo.GetFriendship(ctx, "fit-"+a, "fit-"+b)
		switch {
		case err != nil:
			return ""
		case f.Accepted:
			return "friends"
		}
		return "pending"
	}
	if rel, err := c.AddFriend(ctx, anaID, boID); err != nil || rel != social.RelationOutgoing {
		t.Fatalf("AddFriend = %q, %v", rel, err)
	}
	people.await(t, "the request", func() bool { return friends(anaID, boID) == "pending" })
	if err := c.AcceptFriend(ctx, boID, anaID); err != nil {
		t.Fatal(err)
	}
	people.await(t, "accepted", func() bool { return friends(anaID, boID) == "friends" })

	// Ana renames herself on kipitid's account page, the profile's only place: the app gets it.
	name := "Ana B"
	want(t, "rename", ana.do("PATCH", "/api/me", map[string]string{"name": name}, nil), http.StatusOK)
	people.await(t, "the new name", func() bool { return people.users[anaID].Name == name })
	if _, err := c.AddFriend(ctx, anaID, anaID); !errors.Is(err, social.ErrSelfFriend) {
		t.Errorf("self = %v", err)
	}

	// Signing out of kipitid ends Ana's sessions in the app signed in from that kipitid session (its sid);
	// unfriending and the import come back as changes.
	signedOut, sid := time.Now(), ana.sessionID()
	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	people.await(t, "signed out", func() bool { return slices.Contains(people.revoked, anaID+"/"+sid) })
	// An app that missed the event, taking its first snapshot, signs her out too: everywhere, the snapshot doesn't
	// say which session ended.
	late := newFitPeople()
	if err := c.Puller(late, late.repo).Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if at := late.before[anaID]; !slices.Contains(late.revoked, anaID) || at.Before(signedOut.Add(-time.Second)) || at.After(time.Now()) {
		t.Errorf("a snapshot revokes before %v (signed out at %v)", at, signedOut)
	}
	if err := c.RemoveFriend(ctx, boID, anaID); err != nil {
		t.Fatal(err)
	}
	people.await(t, "unfriended", func() bool { return friends(anaID, boID) == "" })
	if n, err := c.ImportFriendships(ctx, kipitid.ImportRequest{Friendships: []kipitid.Friendship{{Requester: boID, Addressee: anaID, Accepted: true}}}); err != nil || n != 1 {
		t.Fatalf("import = %d, %v", n, err)
	}
	people.await(t, "imported", func() bool { return friends(anaID, boID) == "friends" })

	// Ana blocks Bo: the app has it, their friendship over; unblocking doesn't bring it back.
	blocked := func() bool {
		b, _, err := people.repo.BlocksBetween(ctx, "fit-"+anaID, "fit-"+boID)
		return err == nil && b
	}
	if err := c.Block(ctx, anaID, boID); err != nil {
		t.Fatal(err)
	}
	people.await(t, "blocked", func() bool { return blocked() && friends(anaID, boID) == "" })
	if err := c.Unblock(ctx, anaID, boID); err != nil {
		t.Fatal(err)
	}
	people.await(t, "unblocked", func() bool { return !blocked() && friends(anaID, boID) == "" })

	// An account deleted on kipitid is deleted in the app.
	want(t, "delete Bo", bo.do("DELETE", "/api/me", map[string]string{"password": password}, nil), http.StatusNoContent)
	people.await(t, "Bo deleted", func() bool { _, ok := people.users[boID]; return !ok })
	// The app that holds Bo from its snapshot learns it from its next snapshot too: kipitid names the deleted.
	late.cursor = kipitid.Cursor{}
	if err := c.Puller(late, late.repo).Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := late.users[boID]; ok || late.users[anaID].Subject == "" {
		t.Errorf("after a snapshot: %+v", late.users)
	}

	// A ban reaches the app as Ana banned, signed out; its lifting as Ana no longer banned.
	people.mu.Lock()
	people.revoked = nil
	people.mu.Unlock()
	want(t, "ban Ana", admin.do("PUT", "/api/admin/users/"+anaID+"/ban", map[string]string{"reason": "spam"}, nil), http.StatusNoContent)
	people.await(t, "Ana banned", func() bool { return people.users[anaID].Banned && slices.Contains(people.revoked, anaID) })
	want(t, "lift Ana's ban", admin.do("DELETE", "/api/admin/users/"+anaID+"/ban", nil, nil), http.StatusNoContent)
	people.await(t, "Ana's ban lifted", func() bool { return !people.users[anaID].Banned })
}
