package client

import (
	"context"
	"net/http"

	"github.com/kipit-labs/kipitid/social"
)

// Block has from block to (subjects), in every app; to isn't told.
func (c *Client) Block(ctx context.Context, from, to string) error {
	return c.call(ctx, http.MethodPut, "/blocks", FriendshipRequest{From: from, To: to}, nil)
}

// Unblock lifts from's block of to; social.ErrNotFound without one.
func (c *Client) Unblock(ctx context.Context, from, to string) error {
	return c.call(ctx, http.MethodDelete, "/blocks", FriendshipRequest{From: from, To: to}, nil)
}

// Block has viewer block other (the app's ids) at kipitid, so in every app. An error is no block: it must be shown.
func (f *Friends) Block(ctx context.Context, viewerID, otherID string) error {
	return f.write(ctx, viewerID, otherID, f.p.c.Block)
}

// Unblock lifts viewer's block of other.
func (f *Friends) Unblock(ctx context.Context, viewerID, otherID string) error {
	return f.write(ctx, viewerID, otherID, f.p.c.Unblock)
}

// upsertBlock makes the app's block of the pair b. One with someone the app doesn't have is skipped.
func (p *Puller) upsertBlock(ctx context.Context, b Block) error {
	blocker, blocked, err := p.pair(ctx, b.Blocker, b.Blocked)
	if err != nil {
		return ignoreNotFound(err)
	}
	have, _, err := p.repo.BlocksBetween(ctx, blocker, blocked)
	if have || err != nil {
		return err
	}
	return p.repo.CreateBlock(ctx, social.Block{BlockerID: blocker, BlockedID: blocked, CreatedAt: b.CreatedAt})
}

// snapshotBlocks makes the app's blocks between the people of the snapshot (their subjects, by the app's id) its own.
// A kipitid that doesn't know blocks sends none at all: the app keeps those it has.
func (p *Puller) snapshotBlocks(ctx context.Context, subject map[string]string, blocks []Block) error {
	if blocks == nil {
		return nil
	}
	want := map[[2]string]bool{}
	for _, b := range blocks {
		want[[2]string{b.Blocker, b.Blocked}] = true
	}
	for id, s := range subject {
		mine, err := p.repo.ListBlocks(ctx, id)
		if err != nil {
			return err
		}
		for _, other := range mine {
			if o, ok := subject[other.ID]; ok && !want[[2]string{s, o}] {
				if err := ignoreNotFound(p.repo.DeleteBlock(ctx, id, other.ID)); err != nil {
					return err
				}
			}
		}
	}
	for _, b := range blocks {
		if err := p.upsertBlock(ctx, b); err != nil {
			return err
		}
	}
	return nil
}

// importedBlocks are the blocks to push with the friendships of the app's users ids (subjects by id), both people
// linked: those they made and, when ids is the one user just linked, those the others made of them.
func (p *Puller) importedBlocks(ctx context.Context, ids map[string]string, linked bool) ([]Block, error) {
	var out []Block
	for id, me := range ids {
		people, err := p.repo.ListBlocks(ctx, id)
		if err != nil {
			return nil, err
		}
		for _, other := range people {
			o, err := p.people.Subject(ctx, other.ID)
			if err := ignoreNotFound(err); err != nil {
				return nil, err
			}
			if o != "" {
				out = append(out, Block{Blocker: me, Blocked: o})
			}
		}
		if !linked {
			continue
		}
		subjects, err := p.people.Subjects(ctx)
		if err != nil {
			return nil, err
		}
		for _, o := range subjects {
			other, err := p.people.UserID(ctx, o)
			if err != nil {
				return nil, err
			}
			blocked, _, err := p.repo.BlocksBetween(ctx, other, id)
			if err != nil {
				return nil, err
			}
			if blocked {
				out = append(out, Block{Blocker: o, Blocked: me})
			}
		}
	}
	return out, nil
}
