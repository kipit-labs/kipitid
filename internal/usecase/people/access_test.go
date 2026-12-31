package people

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

func pair(a, b string) domain.Friendship {
	return domain.Friendship{Friendship: social.Friendship{RequesterID: a, AddresseeID: b}}
}

// A restricted app is told only of the people who may sign in to it and the friendships between them; an app that
// isn't, of everyone. Deletions go to both: they say an id, and the app may hold the user from before.
func TestRestrictedSync(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy", "root"} {
		repos.snap.Users = append(repos.snap.Users, domain.User{Account: accounts.Account{ID: id}})
	}
	repos.snap.Friendships, repos.snap.Deleted = []domain.Friendship{pair("ana", "bo"), pair("bo", "cy")}, []string{"old"}
	repos.events = []domain.Event{
		{Seq: 1, Kind: domain.EventUserUpserted, UserID: "ana"}, {Seq: 2, Kind: domain.EventUserUpserted, UserID: "cy"},
		{Seq: 3, Kind: domain.EventUserBanned, UserID: "cy"}, {Seq: 4, Kind: domain.EventSessionsRevoked, UserID: "cy"},
		{Seq: 5, Kind: domain.EventFriendshipUpserted, UserID: "ana", OtherID: "bo"},
		{Seq: 6, Kind: domain.EventFriendshipUpserted, UserID: "bo", OtherID: "cy"},
		{Seq: 7, Kind: domain.EventFriendshipDeleted, UserID: "cy", OtherID: "ana"}, {Seq: 8, Kind: domain.EventUserDeleted, UserID: "old"},
	}
	repos.setGroups("ana", "family")
	repos.setGroups("bo", "chat:user")
	repos.setGroups("cy", "work")
	repos.setGroups("root", "admin")
	s, _ := newTestService(repos, domain.OIDCClient{ID: "open", AllowedGroups: []string{"family"}},
		domain.OIDCClient{ID: "chat", Restricted: true, Groups: []string{"user"}, AllowedGroups: []string{"family"}})

	for _, c := range []struct {
		app                        string
		users, friendships, events int
	}{{"open", 4, 2, 8}, {"chat", 3, 1, 3}} {
		snap, err := s.Snapshot(ctx, c.app, Aware{})
		if err != nil || len(snap.Users) != c.users || len(snap.Friendships) != c.friendships || len(snap.Deleted) != 1 {
			t.Errorf("%s: snapshot %+v, %v", c.app, snap, err)
		}
		ch, err := s.Changes(ctx, c.app, 0, Aware{})
		if err != nil || len(ch.Events) != c.events || ch.Epoch != snap.Epoch {
			t.Errorf("%s: changes %+v, %v; the snapshot's epoch %q", c.app, ch, err, snap.Epoch)
		}
		if (ch.Epoch == "e") != (c.app == "open") {
			t.Errorf("%s: epoch %q", c.app, ch.Epoch)
		}
	}

	for app, want := range map[string]error{"open": nil, "chat": ErrUnknownUser, "gone": domain.ErrNotFound} {
		if err := s.Knows(ctx, app, "cy"); !errors.Is(err, want) {
			t.Errorf("%s knows Cy: %v, want %v", app, err, want)
		}
	}
	if err := s.Knows(ctx, "chat", "ana"); err != nil {
		t.Errorf("chat knows Ana: %v", err)
	}

	epoch := func() string {
		t.Helper()
		ch, err := s.Changes(ctx, "chat", 0, Aware{})
		if err != nil {
			t.Fatal(err)
		}
		return ch.Epoch
	}
	before := epoch()
	repos.setGroups("cy", "work", "books") // changes nothing for the app
	if epoch() != before {
		t.Error("a new epoch though the same people may sign in")
	}
	repos.setGroups("ana")
	if epoch() == before {
		t.Error("the same epoch once someone lost access")
	}
	if snap, err := s.Snapshot(ctx, "chat", Aware{}); err != nil || len(snap.Users) != 2 {
		t.Errorf("after losing access: %+v, %v", snap.Users, err)
	}

	if _, err := s.Changes(ctx, "gone", 0, Aware{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("changes of an app deleted since = %v", err)
	}
	if _, err := s.Snapshot(ctx, "gone", Aware{}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("snapshot of an app deleted since = %v", err)
	}
	repos.groupsFail = errStorage
	if _, err := s.Changes(ctx, "chat", 0, Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("changes, the groups failing = %v", err)
	}
	if _, err := s.Snapshot(ctx, "chat", Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("snapshot, the groups failing = %v", err)
	}
	s.opts.Clients = func(context.Context) ([]domain.OIDCClient, error) { return nil, errStorage }
	if _, err := s.Changes(ctx, "chat", 0, Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("changes, the apps failing = %v", err)
	}
}

// A restricted app is poked when who may sign in to it changed, which the log doesn't say.
func TestPokesAccessChanges(t *testing.T) {
	repos := newFakeRepos()
	s, p := newTestService(repos, domain.OIDCClient{ID: "chat", Poke: "http://chat/poke", Restricted: true, AllowedGroups: []string{"family"}},
		domain.OIDCClient{ID: "open", Poke: "http://open/poke"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	poke := func() string {
		t.Helper()
		select {
		case u := <-p.pokes:
			return u
		case <-time.After(5 * time.Second):
			t.Fatal("no poke")
			return ""
		}
	}
	poke() // both, at start
	poke()
	repos.setGroups("ana", "family")
	s.Kick()
	if u := poke(); u != "http://chat/poke" {
		t.Errorf("poked %s", u)
	}
	cancel()
	<-done
	if len(p.pokes) != 0 {
		t.Errorf("also poked %s", <-p.pokes)
	}
}

// Who may sign in to one app can't be read: the apps before it are still poked, and no one's poking stops.
func TestPokesAccessFailing(t *testing.T) {
	repos := newFakeRepos()
	s, _ := newTestService(repos, domain.OIDCClient{ID: "open", Poke: "http://open/poke"},
		domain.OIDCClient{ID: "chat", Poke: "http://chat/poke", Restricted: true, AllowedGroups: []string{"family"}})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pokers := map[string]poker{}
	repos.groupsFail = errStorage
	if added := s.follow(ctx, pokers); len(added) != 1 || len(pokers) != 1 {
		t.Errorf("the groups failing: added %d, following %d", len(added), len(pokers))
	}
	repos.groupsFail = nil
	if added := s.follow(ctx, pokers); len(added) != 1 || len(pokers) != 2 {
		t.Errorf("the groups back: added %d, following %d", len(added), len(pokers))
	}
	repos.groupsFail = errStorage
	if added := s.follow(ctx, pokers); len(added) != 0 || len(pokers) != 2 {
		t.Errorf("the groups failing again: added %d, following %d", len(added), len(pokers))
	}
}
