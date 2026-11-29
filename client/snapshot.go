package client

import (
	"context"
	"net/http"
)

// snapshot replaces the app's copy with kipitid's snapshot, deleting the users and friendships it doesn't hold
// (deleted while the app wasn't looking, or lost to a restore), and saves its cursor. Friendships with someone not
// from kipitid (waiting to be imported) stay.
func (p *Puller) snapshot(ctx context.Context) (Cursor, error) {
	var snap Snapshot
	if err := p.c.call(ctx, http.MethodGet, "/snapshot", nil, &snap); err != nil {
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
	held, err := p.people.Subjects(ctx)
	if err != nil {
		return Cursor{}, err
	}
	for _, s := range held {
		if !keep[s] {
			if err := p.people.DeleteUser(ctx, s); err != nil {
				return Cursor{}, err
			}
		}
	}
	want := map[[2]string]bool{}
	for _, f := range snap.Friendships {
		if err := p.upsertFriendship(ctx, f); err != nil {
			return Cursor{}, err
		}
		want[pairKey(f.Requester, f.Addressee)] = true
	}
	if err := p.dropFriendships(ctx, snap.Users, want); err != nil {
		return Cursor{}, err
	}
	cur := Cursor{Epoch: snap.Epoch, Seq: snap.Cursor}
	return cur, p.people.SetCursor(ctx, cur)
}

// revoke signs u out as the events the snapshot stands for would have: all of a banned user's sessions, and those
// made before the user's last sign-out everywhere.
func (p *Puller) revoke(ctx context.Context, u User) error {
	switch {
	case u.Banned:
		return p.people.RevokeSessions(ctx, u.Subject, p.c.now())
	case u.SessionsRevokedAt != nil:
		return p.people.RevokeSessions(ctx, u.Subject, *u.SessionsRevokedAt)
	}
	return nil
}

// dropFriendships deletes the app's friendships between users that aren't in want.
func (p *Puller) dropFriendships(ctx context.Context, users []User, want map[[2]string]bool) error {
	subject := map[string]string{} // by the app's id
	for _, u := range users {
		id, err := p.people.UserID(ctx, u.Subject)
		if err := ignoreNotFound(err); err != nil {
			return err
		}
		if id != "" {
			subject[id] = u.Subject
		}
	}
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
