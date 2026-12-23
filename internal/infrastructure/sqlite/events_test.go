package sqlite

import (
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

type seen struct {
	kind        domain.EventKind
	user, other string
	row         bool // the event came with its current row
}

// since returns the events after cursor, all pages, and the cursor to ask after next.
func since(t *testing.T, s *Store, cursor int64) ([]seen, int64) {
	t.Helper()
	var out []seen
	for {
		ch, err := s.Changes(ctx, cursor, 2)
		if err != nil {
			t.Fatalf("Changes(%d): %v", cursor, err)
		}
		for _, e := range ch.Events {
			if e.Seq <= cursor {
				t.Fatalf("event %d after cursor %d", e.Seq, cursor)
			}
			out = append(out, seen{e.Kind, e.UserID, e.OtherID, e.User != nil || e.Friendship != nil || e.Block != nil})
		}
		cursor = ch.Cursor
		if !ch.More {
			return out, cursor
		}
	}
}

func latest(t *testing.T, s *Store) int64 {
	t.Helper()
	seq, err := s.LatestSeq(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func expect(t *testing.T, what string, got []seen, want ...seen) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: events %+v, want %+v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: event %d = %+v, want %+v", what, i, got[i], want[i])
		}
	}
}

// Every change the apps copy writes its event in the same statement: people, bans, friendships, sign-outs. What they
// don't see (passwords, an unchanged profile, sessions running out) writes none.
func TestEventsRecordChanges(t *testing.T) {
	s := newStore(t)
	cursor := latest(t, s)
	ana := user(t, s, "ana@b.c")
	bo := user(t, s, "bo@b.c")
	user(t, s, "admin@b.c", "admin")
	_, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "ana@b.c", PasswordHash: "h"}})
	is(t, "duplicate email", err, domain.ErrConflict)
	got, cursor := since(t, s, cursor)
	if len(got) != 3 || got[0] != (seen{domain.EventUserUpserted, ana.ID, "", true}) || got[1].user != bo.ID {
		t.Fatalf("created: %+v", got)
	}

	ana.Name = "Ana B"
	must(t, s.UpdateProfile(ctx, ana))
	must(t, s.UpdateProfile(ctx, ana)) // unchanged
	must(t, s.UpdatePassword(ctx, ana.ID, "h2"))
	now := time.Now()
	must(t, s.SetBan(ctx, bo.ID, &now, "spam"))
	must(t, s.SetBan(ctx, bo.ID, nil, ""))
	got, cursor = since(t, s, cursor)
	expect(t, "profile and ban", got, seen{domain.EventUserUpserted, ana.ID, "", true}, seen{domain.EventUserBanned, bo.ID, "", true},
		seen{domain.EventUserUpserted, bo.ID, "", true})

	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: ana.ID, AddresseeID: bo.ID, CreatedAt: now}))
	is(t, "the pair again", s.CreateFriendship(ctx, social.Friendship{RequesterID: bo.ID, AddresseeID: ana.ID, CreatedAt: now}), social.ErrConflict)
	must(t, s.AcceptFriendship(ctx, ana.ID, bo.ID, now))
	got, cursor = since(t, s, cursor)
	expect(t, "friendship", got, seen{domain.EventFriendshipUpserted, ana.ID, bo.ID, true}, seen{domain.EventFriendshipUpserted, ana.ID, bo.ID, true})

	for _, h := range []string{"a", "b", "c", "d", "old"} {
		exp := time.Now().Add(time.Hour)
		if h == "old" {
			exp = time.Now().Add(-time.Minute)
		}
		must(t, s.CreateSession(ctx, domain.Session{ID: h, TokenHash: h, UserID: ana.ID, ExpiresAt: exp}))
	}
	must(t, s.DeleteSession(ctx, "a"))
	must(t, s.DeleteSession(ctx, "a")) // gone already
	must(t, s.DeleteSessionByID(ctx, ana.ID, "b"))
	must(t, s.ExpireSession(ctx, "c"))
	must(t, s.DeleteExpiredSessions(ctx))
	must(t, s.DeleteUserSessions(ctx, ana.ID, ""))
	// None left (the last one ran out), as when a password is reset: the apps still end theirs.
	must(t, s.DeleteUserSessions(ctx, ana.ID, ""))
	before := cursor
	got, cursor = since(t, s, cursor)
	revoked := seen{domain.EventSessionsRevoked, ana.ID, "", true}
	expect(t, "sessions", got, revoked, revoked, revoked, revoked)
	// One session's end names it, so the apps end only what signed in from it; the others end them all.
	if ch, err := s.Changes(ctx, before, 10); err != nil || len(ch.Events) != 4 || ch.Events[0].SessionID != "a" ||
		ch.Events[1].SessionID != "b" || ch.Events[2].SessionID != "" || ch.Events[3].SessionID != "" {
		t.Errorf("sessions ended: %+v, %v", ch.Events, err)
	}
	// The apps revoke what was signed in before it, from a snapshot too.
	if u, err := s.GetUser(ctx, ana.ID); err != nil || u.SessionsRevokedAt == nil || time.Since(*u.SessionsRevokedAt) > time.Minute {
		t.Errorf("sessions revoked at = %v, %v", u.SessionsRevokedAt, err)
	}
	if u, _ := s.GetUser(ctx, bo.ID); u.SessionsRevokedAt != nil {
		t.Errorf("Bo's sessions revoked at %v", u.SessionsRevokedAt)
	}

	must(t, s.DeleteUser(ctx, bo.ID))
	got, _ = since(t, s, cursor)
	// The friendship goes with Bo; the deleted come without a row.
	expect(t, "deleted", got, seen{domain.EventFriendshipDeleted, ana.ID, bo.ID, false}, seen{domain.EventUserDeleted, bo.ID, "", false})
}

// Each event comes with the row as it is now, not as it was: an app catching up writes the latest once.
func TestChangesCarryCurrentRows(t *testing.T) {
	s := newStore(t)
	cursor := latest(t, s)
	ana := user(t, s, "ana@b.c")
	bo := user(t, s, "bo@b.c")
	ana.Name, ana.Language, ana.Unit, ana.Visibility = "Ana B", "fr", domain.UnitLb, social.VisibilityPublic
	must(t, s.UpdateProfile(ctx, ana))
	at := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: bo.ID, AddresseeID: ana.ID, CreatedAt: at}))
	must(t, s.AcceptFriendship(ctx, bo.ID, ana.ID, at.Add(time.Hour)))
	ch, err := s.Changes(ctx, cursor, 100)
	if err != nil || len(ch.Events) != 5 || ch.More || ch.Epoch == "" || ch.Cursor != ch.Events[4].Seq {
		t.Fatalf("changes = %+v, %v", ch, err)
	}
	for _, e := range ch.Events {
		if !e.At.Equal(time.UnixMicro(e.Seq)) {
			t.Errorf("event %d at %v", e.Seq, e.At)
		}
	}
	if u := ch.Events[0].User; u == nil || u.Name != "Ana B" || u.Language != "fr" || u.Unit != domain.UnitLb || u.Visibility != social.VisibilityPublic {
		t.Errorf("first event's user = %+v", u)
	}
	f := ch.Events[3].Friendship
	if f == nil || f.RequesterID != bo.ID || f.AddresseeID != ana.ID || !f.Accepted || !f.CreatedAt.Equal(at) ||
		f.AcceptedAt == nil || !f.AcceptedAt.Equal(at.Add(time.Hour)) {
		t.Errorf("friendship = %+v", f)
	}
	if again, err := s.Changes(ctx, ch.Cursor, 100); err != nil || len(again.Events) != 0 || again.Cursor != ch.Cursor {
		t.Errorf("nothing new = %+v, %v", again, err)
	}
}

// A cursor kipitid no longer has is refused: older than the events kept, or one it never kept (a restore). Pruning
// keeps the newest event, so the last cursor handed out still works; a new epoch too.
func TestCursorsAndEpochs(t *testing.T) {
	s := newStore(t)
	ana := user(t, s, "ana@b.c")
	first := latest(t, s)
	user(t, s, "bo@b.c")
	last := latest(t, s)
	_, err := s.Changes(ctx, last+1, 10)
	is(t, "a cursor from the future", err, domain.ErrCursorUnknown)

	must(t, s.PruneEvents(ctx, time.Now().Add(time.Hour)))
	_, err = s.Changes(ctx, first, 10)
	is(t, "a pruned cursor", err, domain.ErrCursorPruned)
	if !errors.Is(err, domain.ErrGone) {
		t.Errorf("pruned isn't gone: %v", err)
	}
	if ch, err := s.Changes(ctx, last, 10); err != nil || len(ch.Events) != 0 {
		t.Fatalf("the newest is kept: %+v, %v", ch, err)
	}

	snap, err := s.Snapshot(ctx)
	if err != nil || snap.Cursor != last || len(snap.Users) != 2 || snap.Users[0].ID != ana.ID || len(snap.Friendships) != 0 {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	must(t, s.NewEpoch(ctx))
	again, err := s.Snapshot(ctx)
	if err != nil || again.Epoch == snap.Epoch || again.Cursor <= last {
		t.Fatalf("new epoch: %+v (was %+v), %v", again, snap, err)
	}
	if ch, err := s.Changes(ctx, last, 10); err != nil || len(ch.Events) != 0 || ch.Cursor != again.Cursor || ch.Epoch != again.Epoch {
		t.Errorf("the epoch's own event isn't sent, the cursor moves past it: %+v, %v", ch, err)
	}
	if ch, err := s.Changes(ctx, again.Cursor, 10); err != nil || len(ch.Events) != 0 {
		t.Errorf("after the new epoch's snapshot: %+v, %v", ch, err)
	}
}

func TestSnapshotFriendships(t *testing.T) {
	s := newStore(t)
	ana, bo, cy := user(t, s, "ana@b.c"), user(t, s, "bo@b.c"), user(t, s, "cy@b.c")
	at := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: ana.ID, AddresseeID: bo.ID, CreatedAt: at}))
	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: cy.ID, AddresseeID: ana.ID, CreatedAt: at}))
	must(t, s.AcceptFriendship(ctx, cy.ID, ana.ID, at))
	snap, err := s.Snapshot(ctx)
	if err != nil || len(snap.Users) != 3 || len(snap.Friendships) != 2 {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	accepted := 0
	for _, f := range snap.Friendships {
		if f.Accepted {
			accepted++
			if f.RequesterID != cy.ID || f.AcceptedAt == nil {
				t.Errorf("accepted = %+v", f)
			}
		}
	}
	if accepted != 1 {
		t.Errorf("friendships = %+v", snap.Friendships)
	}
}

// A snapshot names the deleted, kept forever, so an app deletes them and only them: one missing from it is not gone.
func TestSnapshotDeleted(t *testing.T) {
	s := newStore(t)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	snap, err := s.Snapshot(ctx)
	if err != nil || snap.Deleted == nil || len(snap.Deleted) != 0 {
		t.Fatalf("nobody deleted: %+v, %v", snap.Deleted, err)
	}
	must(t, s.DeleteUser(ctx, bo.ID))
	must(t, s.PruneEvents(ctx, time.Now().Add(time.Hour)))
	snap, err = s.Snapshot(ctx)
	if err != nil || len(snap.Deleted) != 1 || snap.Deleted[0] != bo.ID || len(snap.Users) != 1 || snap.Users[0].ID != ana.ID {
		t.Errorf("deleted = %+v, users %d, %v", snap.Deleted, len(snap.Users), err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Blocking ends the friendship and unblocking the request sent since, each with its events, in the same transaction;
// a deleted account takes its blocks with it.
func TestBlockEvents(t *testing.T) {
	s := newStore(t)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	at := time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)
	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: ana.ID, AddresseeID: bo.ID, CreatedAt: at}))
	cursor := latest(t, s)
	block := social.Block{BlockerID: ana.ID, BlockedID: bo.ID, CreatedAt: at}
	must(t, s.CreateBlock(ctx, block))
	must(t, s.CreateBlock(ctx, block)) // again: nothing to tell
	got, cursor := since(t, s, cursor)
	expect(t, "blocked", got, seen{domain.EventFriendshipDeleted, ana.ID, bo.ID, false}, seen{domain.EventBlockUpserted, ana.ID, bo.ID, true})
	if snap, err := s.Snapshot(ctx); err != nil || len(snap.Blocks) != 1 || !snap.Blocks[0].CreatedAt.Equal(at) || snap.Blocks[0].BlockerID != ana.ID {
		t.Errorf("snapshot = %+v, %v", snap, err)
	}

	must(t, s.CreateFriendship(ctx, social.Friendship{RequesterID: bo.ID, AddresseeID: ana.ID, CreatedAt: at}))
	must(t, s.DeleteBlock(ctx, ana.ID, bo.ID))
	got, cursor = since(t, s, cursor)
	expect(t, "unblocked", got, seen{domain.EventFriendshipUpserted, bo.ID, ana.ID, false}, seen{domain.EventBlockDeleted, ana.ID, bo.ID, false},
		seen{domain.EventFriendshipDeleted, bo.ID, ana.ID, false})

	if s.CreateBlock(ctx, social.Block{BlockerID: ana.ID, BlockedID: "nobody", CreatedAt: at}) == nil {
		t.Error("blocked someone who isn't there")
	}
	must(t, s.CreateBlock(ctx, block))
	must(t, s.DeleteUser(ctx, bo.ID))
	got, _ = since(t, s, cursor)
	expect(t, "deleted", got, seen{domain.EventBlockUpserted, ana.ID, bo.ID, false}, seen{domain.EventBlockDeleted, ana.ID, bo.ID, false},
		seen{domain.EventUserDeleted, bo.ID, "", false})
}
