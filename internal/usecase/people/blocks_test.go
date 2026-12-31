package people

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

func TestBlock(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy"} {
		repos.addUser(id, id)
	}
	repos.ban("cy")
	s, _ := newTestService(repos)
	for name, c := range map[string]struct {
		got, want error
	}{
		"as nobody":          {s.Block(ctx, "nobody", "bo"), ErrUnknownUser},
		"as someone banned":  {s.Block(ctx, "cy", "bo"), ErrUserBanned},
		"nobody":             {s.Block(ctx, "ana", "nobody"), domain.ErrNotFound},
		"oneself":            {s.Block(ctx, "ana", "ana"), social.ErrSelfBlock},
		"unblock, as nobody": {s.Unblock(ctx, "nobody", "bo"), ErrUnknownUser},
		"unblock, no block":  {s.Unblock(ctx, "ana", "bo"), domain.ErrNotFound},
		"someone banned":     {s.Block(ctx, "ana", "cy"), nil},
		"someone":            {s.Block(ctx, "ana", "bo"), nil},
	} {
		if !domain.IsKind(c.got, c.want) {
			t.Errorf("%s = %v, want %v", name, c.got, c.want)
		}
	}
	// Bo's request goes out, and Ana can't accept it: she isn't shown it.
	if rel, err := s.AddFriend(ctx, "bo", "ana"); rel != social.RelationOutgoing || err != nil {
		t.Errorf("the blocked asking = %q, %v", rel, err)
	}
	if err := s.AcceptFriend(ctx, "ana", "bo"); !domain.IsKind(err, domain.ErrNotFound) {
		t.Errorf("accepting it = %v", err)
	}
	if _, err := s.AddFriend(ctx, "ana", "bo"); !errors.Is(err, social.ErrUnblockFirst) {
		t.Errorf("asking the blocked = %v", err)
	}
	if err := s.Unblock(ctx, "ana", "bo"); err != nil {
		t.Fatal(err)
	}
	if _, err := repos.GetFriendship(ctx, "ana", "bo"); !domain.IsKind(err, domain.ErrNotFound) {
		t.Errorf("unblocking brought back %v", err)
	}
}

// An app that doesn't say it knows blocks gets none, nor the requests they hide, and is told on; one that does gets
// them all in another epoch, so it takes a snapshot when it comes to know them.
func TestBlocksSync(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy"} {
		repos.snap.Users = append(repos.snap.Users, repos.addUser(id, id))
	}
	block := social.Block{BlockerID: "ana", BlockedID: "bo"}
	if err := repos.CreateBlock(ctx, block); err != nil {
		t.Fatal(err)
	}
	hidden, shown := pair("bo", "ana"), pair("cy", "ana")
	repos.snap.Friendships, repos.snap.Blocks = []domain.Friendship{hidden, shown}, []social.Block{block}
	repos.events = []domain.Event{
		{Seq: 1, Kind: domain.EventBlockUpserted, UserID: "ana", OtherID: "bo", Block: &block},
		{Seq: 2, Kind: domain.EventFriendshipUpserted, UserID: "bo", OtherID: "ana", Friendship: &hidden},
		{Seq: 3, Kind: domain.EventFriendshipUpserted, UserID: "cy", OtherID: "ana", Friendship: &shown},
		{Seq: 4, Kind: domain.EventBlockDeleted, UserID: "cy", OtherID: "ana"},
	}
	repos.setGroups("ana", "family")
	repos.setGroups("cy", "family")
	s, _ := newTestService(repos, domain.OIDCClient{ID: "fit"},
		domain.OIDCClient{ID: "chat", Restricted: true, AllowedGroups: []string{"family"}})
	var log bytes.Buffer
	s.opts.Log = slog.New(slog.NewTextHandler(&log, nil))

	epochs := map[string]bool{}
	for _, c := range []struct {
		app                         string
		knows                       bool
		friendships, blocks, events int
	}{{"fit", true, 2, 1, 4}, {"fit", false, 1, 0, 1}, {"chat", true, 1, 0, 2}, {"chat", false, 1, 0, 1}} {
		snap, err := s.Snapshot(ctx, c.app, Aware{Blocks: c.knows})
		if err != nil || len(snap.Friendships) != c.friendships || len(snap.Blocks) != c.blocks || (snap.Blocks != nil) != c.knows {
			t.Errorf("%+v: snapshot %+v, %v", c, snap, err)
		}
		ch, err := s.Changes(ctx, c.app, 0, Aware{Blocks: c.knows})
		if err != nil || len(ch.Events) != c.events || ch.Epoch != snap.Epoch {
			t.Errorf("%+v: changes %+v, %v", c, ch, err)
		}
		if s.Unaware(c.app) == c.knows {
			t.Errorf("%+v: unaware = %v", c, s.Unaware(c.app))
		}
		epochs[ch.Epoch] = true
	}
	if len(epochs) != 4 || !epochs["e"] {
		t.Errorf("epochs %v; an app that doesn't know blocks keeps the log's", epochs)
	}
	_, _ = s.Changes(ctx, "chat", 0, Aware{})
	if n := strings.Count(log.String(), "doesn't know blocks"); n != 2 {
		t.Errorf("%d warnings, want one per app: %s", n, &log)
	}
	repos.pairsFail = map[string]error{"blocks": errStorage}
	if _, err := s.Changes(ctx, "fit", 0, Aware{}); !errors.Is(err, errStorage) {
		t.Errorf("blocks failing = %v", err)
	}
}

// An app's blocks add to kipitid's and win over any app's friendships, for users it imported already too (it left
// kipitid and came back). Someone banned stays blocked, for when the ban is lifted.
func TestImportBlocks(t *testing.T) {
	ctx := context.Background()
	repos := newFakeRepos()
	for _, id := range []string{"ana", "bo", "cy", "gus"} {
		repos.addUser(id, id)
	}
	repos.ban("gus")
	s, _ := newTestService(repos)
	if err := repos.CreateFriendship(ctx, social.Friendship{RequesterID: "ana", AddresseeID: "bo"}); err != nil {
		t.Fatal(err)
	}
	blocks := func(want ...string) {
		t.Helper()
		var got []string
		for _, id := range []string{"ana", "bo", "cy", "gus"} {
			ps, err := repos.ListBlocks(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range ps {
				got = append(got, id+">"+p.ID)
			}
		}
		if strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("blocks %v, want %v", got, want)
		}
	}
	n, err := s.Import(ctx, "fit", []social.Friendship{{RequesterID: "bo", AddresseeID: "ana", Accepted: true}, {RequesterID: "cy", AddresseeID: "bo"}},
		[]social.Block{{BlockerID: "ana", BlockedID: "bo"}, {BlockerID: "ana", BlockedID: "bo"}, {BlockerID: "ana", BlockedID: "gus"},
			{BlockerID: "ana", BlockedID: "ana"}, {BlockerID: "ana", BlockedID: "nobody"}}, []string{"ana", "bo"}, "")
	if n != 3 || err != nil {
		t.Errorf("import = %d, %v", n, err)
	}
	blocks("ana>bo", "ana>gus")
	if _, err := repos.GetFriendship(ctx, "ana", "bo"); !domain.IsKind(err, domain.ErrNotFound) {
		t.Errorf("still friends: %v", err)
	}
	ab := []social.Block{{BlockerID: "ana", BlockedID: "bo"}}
	if err := s.Unblock(ctx, "ana", "bo"); err != nil {
		t.Fatal(err)
	}
	blocks("ana>gus")
	if n, err := s.Import(ctx, "fit", nil, ab, nil, ""); n != 1 || err != nil {
		t.Errorf("imported again = %d, %v", n, err)
	}
	blocks("ana>gus", "ana>bo")

	if _, err := s.Import(ctx, "fit", make([]social.Friendship, MaxImport), ab, nil, ""); !errors.Is(err, ErrImportTooLarge) {
		t.Errorf("too many together = %v", err)
	}
	cy := []social.Block{{BlockerID: "cy", BlockedID: "bo"}}
	repos.pairsFail = map[string]error{"blocks": errStorage}
	if _, err := s.Import(ctx, "fit", nil, cy, nil, ""); !errors.Is(err, errStorage) {
		t.Errorf("blocks failing = %v", err)
	}
	repos.fail = errStorage
	if _, err := s.Import(ctx, "fit", nil, cy, nil, ""); !errors.Is(err, errStorage) {
		t.Errorf("storage failing = %v", err)
	}
}
