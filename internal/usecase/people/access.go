package people

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// A restricted app copies only the people who may sign in to it. The epoch it is given says who they are too: when
// that changes, its epoch does, and it takes a snapshot. Someone who lost access is missing from it, so the app ends
// their sessions and keeps their data.

// access is who may sign in to a restricted app, by id; nil when anyone may.
type access map[string]bool

func (s *Service) access(ctx context.Context, c domain.OIDCClient) (access, error) {
	if !c.Restricted {
		return nil, nil
	}
	members, err := s.repos.GroupMembers(ctx)
	if err != nil {
		return nil, err
	}
	in := access{}
	for id, groups := range members {
		if c.Allows(groups) {
			in[id] = true
		}
	}
	return in, nil
}

func (a access) has(ids ...string) bool {
	return a == nil || !slices.ContainsFunc(ids, func(id string) bool { return !a[id] })
}

// Aware is what an app says it knows, besides people and friendships: an older one goes without the rest.
type Aware struct {
	Blocks, Spaces bool
}

// epoch is the log's epoch as the app is given it. Coming to know blocks or spaces changes it too: the app takes a
// snapshot, with those made before.
func (a access) epoch(log string, knows Aware) string {
	if knows.Blocks {
		log += "\nblocks"
	}
	if knows.Spaces {
		log += "\nspaces"
	}
	if a == nil && knows == (Aware{}) {
		return log
	}
	h := sha256.Sum256([]byte(log + "\n" + strings.Join(slices.Sorted(maps.Keys(a)), "\n")))
	return hex.EncodeToString(h[:16])
}

// space is sp as the app may be told of it: with its members who may sign in to it. With none of them, only its id: the
// app may have it from when there was one, whom it must let in no more.
func (a access) space(sp spaces.Space) spaces.Space {
	sp.Members = slices.DeleteFunc(slices.Clone(sp.Members), func(m spaces.Member) bool { return !a.has(m.PersonID) })
	if len(sp.Members) == 0 {
		return spaces.Space{ID: sp.ID}
	}
	return sp
}

// event is whether the app may be told e. A deletion says only an id, and the app may hold the user from before; a space
// is told as space makes it.
func (a access) event(e domain.Event) bool {
	switch e.Kind {
	case domain.EventUserDeleted, domain.EventSpaceUpserted, domain.EventSpaceDeleted:
		return true
	case domain.EventFriendshipUpserted, domain.EventFriendshipDeleted, domain.EventBlockUpserted, domain.EventBlockDeleted:
		return a.has(e.UserID, e.OtherID)
	default:
		return a.has(e.UserID)
	}
}

// Knows is nil when app clientID may know of user id: anyone, or, for a restricted app, who may sign in to it.
func (s *Service) Knows(ctx context.Context, clientID, id string) error {
	c, err := s.client(ctx, clientID)
	if err != nil {
		return err
	}
	in, err := s.access(ctx, c)
	if err == nil && !in.has(id) {
		err = ErrUnknownUser
	}
	return err
}

// client is the app clientID, whose credentials were checked.
func (s *Service) client(ctx context.Context, clientID string) (domain.OIDCClient, error) {
	clients, err := s.opts.Clients(ctx)
	if err != nil {
		return domain.OIDCClient{}, err
	}
	i := slices.IndexFunc(clients, func(c domain.OIDCClient) bool { return c.ID == clientID })
	if i < 0 {
		return domain.OIDCClient{}, domain.ErrNotFound // deleted since
	}
	return clients[i], nil
}
