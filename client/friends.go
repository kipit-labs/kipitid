package client

import (
	"context"

	"github.com/kipit-labs/kipitid/social"
)

// maxImport is how many friendships kipitid takes in one import: more go in parts. Each part merges on its own, and
// merging again changes nothing, so a retry after a failed part is safe.
const maxImport = 5000

// Friends is the app's social.Service once connected to kipitid: the reads stay on the app's copy, while AddFriend
// and RemoveFriend go to kipitid as the users' subjects. It serves socialhttp.Mount as social.Service does, so the
// app's main picks one or the other and its handlers don't know which.
//
// Each write pulls (Sync) before it returns: the UI refetches at once, before kipitid's poke, and finds the change
// in the copy. Pulling keeps the sync the copy's only writer, so a write applied twice or out of order can't happen.
type Friends struct {
	*social.Service
	p *Puller
}

// Friends sends svc's friend actions to kipitid; svc is the app's social.Service over the puller's social.Repo.
func (p *Puller) Friends(svc *social.Service) *Friends { return &Friends{Service: svc, p: p} }

// AddFriend sends viewer's friend request to other, or accepts other's (the app's ids); social.ErrUnauthorized
// signed out, social.ErrNotFound when either has no subject.
func (f *Friends) AddFriend(ctx context.Context, viewerID, otherID string) (social.Relation, error) {
	from, to, err := f.p.subjects(ctx, viewerID, otherID)
	if err != nil {
		return "", err
	}
	rel, err := f.p.c.AddFriend(ctx, from, to)
	if err == nil {
		f.p.pull(ctx)
	}
	return rel, err
}

// RemoveFriend unfriends, cancels viewer's request or declines other's (the app's ids).
func (f *Friends) RemoveFriend(ctx context.Context, viewerID, otherID string) error {
	from, to, err := f.p.subjects(ctx, viewerID, otherID)
	if err == nil {
		err = f.p.c.RemoveFriend(ctx, from, to)
	}
	if err == nil {
		f.p.pull(ctx)
	}
	return err
}

// UpdateProfile changes the profile of the app's user userID at kipitid, which every app then gets, and pulls, so
// the app's settings page reads it back from its copy at once.
func (p *Puller) UpdateProfile(ctx context.Context, userID string, req ProfileRequest) (User, error) {
	s, err := p.people.Subject(ctx, userID)
	if err != nil {
		return User{}, err
	}
	u, err := p.c.UpdateProfile(ctx, s, req)
	if err == nil {
		p.pull(ctx)
	}
	return u, err
}

// Linked pushes the friendships of the app's user userID with its other linked users to kipitid, which merges them,
// and says how many it changed. The app calls it once it gave an existing user their subject (its link step), so
// friends made before kipitid carry over; the first sync pushed those of the users linked by then. On an error the
// link step must fail and be retried, which is safe: kipitid records the user only once all of theirs are in.
func (p *Puller) Linked(ctx context.Context, userID string) (int, error) {
	n, err := p.importFriendships(ctx, []string{userID}, true)
	if n > 0 {
		p.pull(ctx)
	}
	return n, err
}

func (p *Puller) subjects(ctx context.Context, viewerID, otherID string) (string, string, error) {
	if viewerID == "" {
		return "", "", social.ErrUnauthorized
	}
	from, err := p.people.Subject(ctx, viewerID)
	if err != nil {
		return "", "", err
	}
	to, err := p.people.Subject(ctx, otherID)
	return from, to, err
}

// pull is the Sync after a write kipitid took: a failure doesn't undo the write, the next poke or tick brings it.
func (p *Puller) pull(ctx context.Context) {
	if err := p.Sync(ctx); err != nil {
		p.Log.Warn("kipitid: the pull after a write failed, the next one brings it", "err", err)
	}
}

// importAll is the first sync's import: the friendships between the users linked so far, before its snapshot drops
// those kipitid doesn't hold.
func (p *Puller) importAll(ctx context.Context) error {
	subjects, err := p.people.Subjects(ctx)
	if err != nil {
		return err
	}
	ids := make([]string, len(subjects))
	for i, s := range subjects {
		if ids[i], err = p.people.UserID(ctx, s); err != nil {
			return err
		}
	}
	_, err = p.importFriendships(ctx, ids, false)
	return err
}

// importFriendships pushes the friendships of the app's users ids with linked users, each pair once, and names ids
// done on the last part: kipitid then holds their friendships, and importing them again merges nothing. linked says
// ids is the one user just linked, whose pairs merge though kipitid has them as done.
func (p *Puller) importFriendships(ctx context.Context, ids []string, linked bool) (int, error) {
	seen := map[[2]string]bool{}
	var fs []Friendship
	var done []string
	for _, id := range ids {
		me, err := p.people.Subject(ctx, id)
		if err != nil {
			return 0, err
		}
		done = append(done, me)
		cs, err := p.repo.ListConnections(ctx, id)
		if err != nil {
			return 0, err
		}
		for _, c := range cs {
			other, err := p.people.Subject(ctx, c.Person.ID)
			if err := ignoreNotFound(err); err != nil {
				return 0, err
			}
			if other == "" || seen[pairKey(me, other)] {
				continue
			}
			seen[pairKey(me, other)] = true
			f := Friendship{Requester: me, Addressee: other, Accepted: c.Relation == social.RelationFriends}
			asked := c.Relation != social.RelationIncoming
			if f.Accepted { // a connection doesn't say who asked once accepted
				have, err := p.repo.GetFriendship(ctx, id, c.Person.ID)
				if err != nil {
					return 0, err
				}
				asked = have.RequesterID == id
			}
			if !asked {
				f.Requester, f.Addressee = other, me
			}
			fs = append(fs, f)
		}
	}
	var just string
	if linked {
		just = done[0]
	}
	merged := 0
	for len(fs) > 0 || len(done) > 0 {
		part := fs[:min(maxImport, len(fs))]
		fs = fs[len(part):]
		var last []string
		if len(fs) == 0 {
			// shortcut: all of done rides on the last part, so some 30000 linked users fill kipitid's 1 MiB body
			// limit; send done in parts too if an app gets that big.
			last, done = done, nil
		}
		n, err := p.c.ImportFriendships(ctx, ImportRequest{Friendships: part, Done: last, Linked: just})
		if merged += n; err != nil {
			return merged, err
		}
	}
	return merged, nil
}
