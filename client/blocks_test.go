package client_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
)

// blocks are the app's, as "ana>bo" (Ana blocked Bo), by the app's users.
func (e *friendsEnv) blocks(t *testing.T) string {
	t.Helper()
	var out []string
	for _, id := range []string{"app-ana", "app-bo", "app-cy", "local"} {
		ps, err := e.repo.ListBlocks(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			out = append(out, strings.TrimPrefix(id, "app-")+">"+strings.TrimPrefix(p.ID, "app-"))
		}
	}
	return strings.Join(out, " ")
}

func (e *friendsEnv) sync(t *testing.T) {
	t.Helper()
	if err := e.p.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Blocking goes to kipitid and the app's copy has it when it returns; so do the blocks made in other apps, once pulled.
func TestFriendsBlock(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo", "cy")
	ctx := context.Background()
	if err := e.k.Befriend("ana", "bo", true); err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	if err := e.friends.Block(ctx, "app-ana", "app-bo"); err != nil {
		t.Fatal(err)
	}
	if got := e.blocks(t); got != "ana>bo" || len(e.k.Blocks()) != 1 || e.friendshipOf("app-ana", "app-bo") != "" || e.kipitid() != "" {
		t.Errorf("blocked: the app has %q, kipitid %v, friends %q", got, e.k.Blocks(), e.kipitid())
	}
	if _, err := e.friends.AddFriend(ctx, "app-ana", "app-bo"); !errors.Is(err, social.ErrUnblockFirst) {
		t.Errorf("befriend the blocked = %v", err)
	}
	if err := e.friends.Block(ctx, "app-ana", "app-ana"); !errors.Is(err, social.ErrSelfBlock) {
		t.Errorf("block oneself = %v", err)
	}
	if err := e.friends.Block(ctx, "", "app-bo"); !errors.Is(err, social.ErrUnauthorized) {
		t.Errorf("signed out = %v", err)
	}
	// Bo asks: pending for Bo, nothing for Ana.
	if rel, err := e.friends.AddFriend(ctx, "app-bo", "app-ana"); rel != social.RelationOutgoing || err != nil {
		t.Errorf("the blocked asking = %q, %v", rel, err)
	}
	if cs, err := e.friends.Connections(ctx, "app-ana"); err != nil || len(cs.Incoming) != 0 {
		t.Errorf("Ana is shown %+v, %v", cs, err)
	}
	if err := e.friends.Unblock(ctx, "app-ana", "app-bo"); err != nil {
		t.Fatal(err)
	}
	if got := e.blocks(t); got != "" || e.friendshipOf("app-ana", "app-bo") != "" {
		t.Errorf("unblocked: %q, friends %q", got, e.friendshipOf("app-ana", "app-bo"))
	}
	if err := e.friends.Unblock(ctx, "app-ana", "app-bo"); !errors.Is(err, social.ErrNotFound) {
		t.Errorf("unblock again = %v", err)
	}

	// In another app: blocked, unblocked and blocked again before the app pulls.
	for _, err := range []error{e.k.Block("cy", "ana"), e.k.Unblock("cy", "ana"), e.k.Block("cy", "ana"), e.k.Block("bo", "ana"), e.k.Unblock("bo", "ana")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	e.sync(t)
	if got := e.blocks(t); got != "cy>ana" {
		t.Errorf("pulled: %q", got)
	}
	e.k.DeleteUser("cy")
	e.sync(t)
	if got := e.blocks(t); got != "" || len(e.k.Blocks()) != 0 {
		t.Errorf("Cy deleted: %q, kipitid %v", got, e.k.Blocks())
	}
}

func (e *friendsEnv) block(t *testing.T, blocker, blocked string) {
	t.Helper()
	if err := e.repo.CreateBlock(context.Background(), social.Block{BlockerID: blocker, BlockedID: blocked, CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
}

// The first sync and each link push the app's blocks, those others made of the person linked too: the snapshot after
// would drop them. They win over a friendship made elsewhere.
func TestImportBlocks(t *testing.T) {
	e := newFriendsEnv(t, "ana", "bo", "cy")
	ctx := context.Background()
	if err := e.k.Befriend("ana", "bo", true); err != nil {
		t.Fatal(err)
	}
	e.linked("ana", "bo")
	e.repo.AddPersonWithID("app-cy", "Cy", social.VisibilityFriends) // hers, not linked yet
	e.block(t, "app-ana", "app-bo")
	e.block(t, "app-ana", "local")
	e.block(t, "app-bo", "app-cy")
	e.block(t, "app-cy", "app-ana")
	kipitid := func() string {
		var out []string
		for _, b := range e.k.Blocks() {
			out = append(out, b.Blocker+">"+b.Blocked)
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	// The snapshot makes a user for Cy where the app has hers already: as if the link step hadn't run.
	if err := e.p.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if kipitid() != "ana>bo" || e.kipitid() != "" {
		t.Errorf("first sync: kipitid has %q, friends %q", kipitid(), e.kipitid())
	}
	e.block(t, "app-bo", "app-cy")
	e.block(t, "app-cy", "app-ana")
	if n, err := e.p.Linked(ctx, "app-cy"); n != 2 || err != nil {
		t.Errorf("Linked = %d, %v", n, err)
	}
	if kipitid() != "ana>bo bo>cy cy>ana" || e.blocks(t) != "ana>local ana>bo bo>cy cy>ana" && e.blocks(t) != "ana>bo ana>local bo>cy cy>ana" {
		t.Errorf("linked: kipitid has %q, the app %q", kipitid(), e.blocks(t))
	}
}

// A snapshot brings kipitid's blocks and drops the others, but from a kipitid that doesn't know blocks: the app keeps
// its own then. The request sent since a block survives it.
func TestSyncSnapshotBlocks(t *testing.T) {
	e := newSyncEnv(t)
	ctx := context.Background()
	for _, s := range []string{"ana", "bo", "cy"} {
		e.k.setUser(user(s, s))
	}
	e.sync(t)
	between := func(a, b string) bool {
		t.Helper()
		blocked, _, err := e.repo.BlocksBetween(ctx, "app-"+a, "app-"+b)
		if err != nil {
			t.Fatal(err)
		}
		return blocked
	}
	if err := e.repo.CreateBlock(ctx, social.Block{BlockerID: "app-ana", BlockedID: "app-cy", CreatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	e.k.restore(func() {})
	e.sync(t)
	if !between("ana", "cy") {
		t.Error("a kipitid that doesn't know blocks dropped the app's")
	}
	e.k.restore(func() {
		e.k.setFriendship(client.Friendship{Requester: "bo", Addressee: "ana", CreatedAt: t0})
		e.k.mu.Lock()
		e.k.blocks = []client.Block{{Blocker: "ana", Blocked: "bo", CreatedAt: t0.Add(time.Hour)}, {Blocker: "ana", Blocked: "nobody"}}
		e.k.mu.Unlock()
	})
	e.sync(t)
	if !between("ana", "bo") || between("ana", "cy") || e.friendship("ana", "bo") != "bo>ana" {
		t.Errorf("Ana blocks Bo %v, Cy %v; Bo's request %q", between("ana", "bo"), between("ana", "cy"), e.friendship("ana", "bo"))
	}
}

// Whatever the app's storage fails on, the blocks are there once it works again.
func TestSyncBlockFailures(t *testing.T) {
	for _, method := range []string{"CreateBlock", "DeleteBlock", "BlocksBetween", "ListBlocks", "Subject", "UserID", "Subjects"} {
		for _, first := range []bool{false, true} {
			e := newFriendsEnv(t, "ana", "bo", "cy")
			ctx := context.Background()
			failed := 0
			fail := func(do func() error) {
				t.Helper()
				e.app.failOn = method
				if err := do(); errors.Is(err, errBoom) {
					failed++
				} else if err != nil {
					t.Errorf("%s: %v", method, err)
				}
				e.app.failOn = ""
			}
			sync := func() error { return e.p.Sync(ctx) }
			if first {
				e.linked("ana", "bo", "cy")
				e.block(t, "app-cy", "app-bo")
				fail(sync)
			}
			e.sync(t)
			fail(func() error { _, err := e.p.Linked(ctx, "app-ana"); return err })
			if err := errors.Join(e.k.Block("ana", "bo"), e.k.Block("bo", "cy"), e.k.Unblock("bo", "cy")); err != nil {
				t.Fatal(err)
			}
			fail(sync)
			e.sync(t)
			e.block(t, "app-bo", "app-ana") // stale
			e.k.NewEpoch()
			fail(sync)
			e.sync(t)
			want := "ana>bo"
			if first {
				want = "ana>bo cy>bo"
			}
			if got := e.blocks(t); got != want || failed == 0 {
				t.Errorf("%s, first %v: %q, want %q; failed %d times", method, first, got, want, failed)
			}
		}
	}
}
