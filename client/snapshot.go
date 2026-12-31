package client

import (
	"context"
	"net/http"
)

// snapshot replaces the app's copy with kipitid's snapshot, and saves its cursor. It deletes the users the snapshot
// names deleted, and the friendships and blocks between its users it doesn't hold. A user only missing from it is kept and
// signed out, and logged: kipitid may be empty or restored from an old backup, and must not wipe the app. Friendships
// with someone not in the snapshot (waiting to be imported, or missing) stay.
func (p *Puller) snapshot(ctx context.Context) (Cursor, error) {
	// Before the snapshot is taken: someone who signs in since isn't missing from it.
	held, err := p.people.Subjects(ctx)
	if err != nil {
		return Cursor{}, err
	}
	var snap Snapshot
	if err := p.c.call(ctx, http.MethodGet, "/snapshot?"+p.know(), nil, &snap); err != nil {
		return Cursor{}, err
	}
	keep := map[string]bool{}
	for _, u := range snap.Users {
		if err := p.people.UpsertUser(ctx, u); err != nil {
			return Cursor{}, err
		}
		if err := p.revoke(ctx, u); err != nil {
			return Cursor{}, err
		}
		keep[u.Subject] = true
	}
	deleted := map[string]bool{}
	for _, s := range snap.Deleted {
		deleted[s] = true
	}
	for _, s := range held {
		switch {
		case keep[s]:
		case deleted[s]:
			err = p.people.DeleteUser(ctx, s)
		default:
			p.Log.Warn("kipitid's snapshot lacks a user it never deleted: kept, signed out", "subject", s)
			err = p.people.RevokeSessions(ctx, s, "", p.c.now())
		}
		if err != nil {
			return Cursor{}, err
		}
	}
	subject, err := p.subjectsByID(ctx, snap.Users)
	if err != nil {
		return Cursor{}, err
	}
	// First: a block ends the friendship, but not the request the other sent since.
	if err := p.snapshotBlocks(ctx, subject, snap.Blocks); err != nil {
		return Cursor{}, err
	}
	want := map[[2]string]bool{}
	for _, f := range snap.Friendships {
		if err := p.upsertFriendship(ctx, f); err != nil {
			return Cursor{}, err
		}
		want[pairKey(f.Requester, f.Addressee)] = true
	}
	if err := p.dropFriendships(ctx, subject, want); err != nil {
		return Cursor{}, err
	}
	if err := p.snapshotSpaces(ctx, snap); err != nil {
		return Cursor{}, err
	}
	cur := Cursor{Epoch: snap.Epoch, Seq: snap.Cursor}
	return cur, p.people.SetCursor(ctx, cur)
}

// revoke signs u out as the events the snapshot stands for would have: all of a banned user's sessions, and those
// made before the user's last sign-out. A snapshot doesn't say which kipitid session that ended: all of them.
func (p *Puller) revoke(ctx context.Context, u User) error {
	switch {
	case u.Banned:
		return p.people.RevokeSessions(ctx, u.Subject, "", p.c.now())
	case u.SessionsRevokedAt != nil:
		return p.people.RevokeSessions(ctx, u.Subject, "", *u.SessionsRevokedAt)
	}
	return nil
}

func (p *Puller) subjectsByID(ctx context.Context, users []User) (map[string]string, error) {
	subject := map[string]string{}
	for _, u := range users {
		id, err := p.people.UserID(ctx, u.Subject)
		if err := ignoreNotFound(err); err != nil {
			return nil, err
		}
		if id != "" {
			subject[id] = u.Subject
		}
	}
	return subject, nil
}

// dropFriendships deletes the app's friendships between users (their subjects, by the app's id) that aren't in want.
func (p *Puller) dropFriendships(ctx context.Context, subject map[string]string, want map[[2]string]bool) error {
	for id, s := range subject {
		cs, err := p.repo.ListConnections(ctx, id)
		if err != nil {
			return err
		}
		for _, c := range cs {
			other, ok := subject[c.Person.ID]
			if ok && !want[pairKey(s, other)] {
				if err := ignoreNotFound(p.repo.DeleteFriendship(ctx, id, c.Person.ID)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func pairKey(a, b string) [2]string {
	if a > b {
		a, b = b, a
	}
	return [2]string{a, b}
}
