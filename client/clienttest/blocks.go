package clienttest

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/social"
)

// Block has blocker block blocked, as another app would.
func (k *Kipitid) Block(blocker, blocked string) error {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return k.svc.Block(context.Background(), blocker, blocked)
}

// Unblock lifts blocker's block of blocked, as another app would.
func (k *Kipitid) Unblock(blocker, blocked string) error {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return k.svc.Unblock(context.Background(), blocker, blocked)
}

// Blocks are kipitid's now, oldest first.
func (k *Kipitid) Blocks() []client.Block {
	k.apiMu.Lock()
	defer k.apiMu.Unlock()
	return slices.Clone(k.blocks)
}

func (k *Kipitid) blockAt(blocker, blocked string) int {
	return slices.IndexFunc(k.blocks, func(b client.Block) bool { return b.Blocker == blocker && b.Blocked == blocked })
}

func (k *Kipitid) block(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.svc.Block(r.Context(), b.From, b.To))
	}
}

func (k *Kipitid) unblock(w http.ResponseWriter, r *http.Request) {
	var b client.FriendshipRequest
	if k.decode(w, r, &b, func() string { return b.From }) {
		k.reply(w, nil, k.svc.Unblock(r.Context(), b.From, b.To))
	}
}

func (w world) CreateBlock(ctx context.Context, b social.Block) error {
	if err := w.DeleteFriendship(ctx, b.BlockerID, b.BlockedID); err != nil && !errors.Is(err, social.ErrNotFound) {
		return err
	}
	err := w.Fake.CreateBlock(ctx, b)
	if err == nil && w.k.blockAt(b.BlockerID, b.BlockedID) < 0 {
		w.k.blocks = append(w.k.blocks, client.Block{Blocker: b.BlockerID, Blocked: b.BlockedID, CreatedAt: b.CreatedAt})
		w.k.event(client.EventBlockUpserted, b.BlockerID, b.BlockedID)
	}
	return err
}

func (w world) DeleteBlock(ctx context.Context, blocker, blocked string) error {
	i := w.k.blockAt(blocker, blocked)
	if i < 0 {
		return social.ErrNotFound
	}
	w.k.blocks = slices.Delete(w.k.blocks, i, i+1)
	w.k.event(client.EventBlockDeleted, blocker, blocked)
	if f, err := w.GetFriendship(ctx, blocker, blocked); err == nil && f.RequesterID == blocked {
		_ = w.DeleteFriendship(ctx, blocker, blocked)
	}
	return w.Fake.DeleteBlock(ctx, blocker, blocked)
}
