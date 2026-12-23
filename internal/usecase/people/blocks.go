package people

import (
	"context"
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// Block has from block to, in every app. to isn't told: their events say only that the friendship ended.
func (s *Service) Block(ctx context.Context, from, to string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.social.Block(ctx, from, to)
}

// Unblock lifts from's block of to; ErrNotFound without one.
func (s *Service) Unblock(ctx context.Context, from, to string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.social.Unblock(ctx, from, to)
}

// saw keeps whether app c said it knows blocks when it last pulled, and logs, once until it changes, that it doesn't:
// it goes on showing two people each other's public posts though one blocked the other.
func (s *Service) saw(c domain.OIDCClient, blocks bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unaware[c.ID] == !blocks {
		return
	}
	s.unaware[c.ID] = !blocks
	if !blocks {
		s.opts.Log.Warn("an app doesn't know blocks: update it before opening registration to strangers", "client", c.ID)
	}
}

// Unaware is whether the app clientID last pulled without knowing blocks; false until it pulls.
func (s *Service) Unaware(clientID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unaware[clientID]
}

// withoutBlocks is ch for an app that doesn't know blocks: without them, nor the friend requests they hide, which it
// would show to who blocked.
func (s *Service) withoutBlocks(ctx context.Context, events []domain.Event) ([]domain.Event, error) {
	out := events[:0]
	for _, e := range events {
		switch {
		case e.Kind == domain.EventBlockUpserted, e.Kind == domain.EventBlockDeleted:
			continue
		case e.Friendship != nil && !e.Friendship.Accepted:
			blocked, _, err := s.repos.BlocksBetween(ctx, e.Friendship.AddresseeID, e.Friendship.RequesterID)
			if err != nil {
				return nil, err
			}
			if blocked {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// hideBlocks is withoutBlocks for a snapshot.
func hideBlocks(snap *domain.Snapshot) {
	blocked := map[[2]string]bool{}
	for _, b := range snap.Blocks {
		blocked[[2]string{b.BlockerID, b.BlockedID}] = true
	}
	snap.Friendships = slices.DeleteFunc(snap.Friendships, func(f domain.Friendship) bool {
		return !f.Accepted && blocked[[2]string{f.AddresseeID, f.RequesterID}]
	})
	snap.Blocks = nil
}

// importBlock adds b to kipitid's blocks, ending the pair's friendship, and says whether it was new.
func (s *Service) importBlock(ctx context.Context, b social.Block) (bool, error) {
	have, _, err := s.repos.BlocksBetween(ctx, b.BlockerID, b.BlockedID)
	if have || err != nil {
		return false, err
	}
	b.CreatedAt = s.opts.Now().UTC()
	return true, s.repos.CreateBlock(ctx, b)
}
