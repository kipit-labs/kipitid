package socialtest

import (
	"context"
	"slices"

	"github.com/kipit-labs/kipitid/social"
)

func (f *Fake) blocked(blocker, blocked string) bool {
	return slices.ContainsFunc(f.blocks, func(b social.Block) bool { return b.BlockerID == blocker && b.BlockedID == blocked })
}

// shows is whether viewer sees what author left on the item.
func (f *Fake) shows(viewer, item, author string) bool {
	if author == viewer {
		return true
	}
	owner := f.owners[item]
	return !f.blocked(author, viewer) && !f.blocked(viewer, author) && !f.blocked(author, owner) && !f.blocked(owner, author)
}

func (f *Fake) CreateBlock(_ context.Context, b social.Block) error {
	if !f.blocked(b.BlockerID, b.BlockedID) {
		f.blocks = append(f.blocks, b)
	}
	delete(f.pairs, key(b.BlockerID, b.BlockedID))
	return nil
}

func (f *Fake) DeleteBlock(_ context.Context, blocker, blocked string) error {
	if !f.blocked(blocker, blocked) {
		return social.ErrNotFound
	}
	f.blocks = slices.DeleteFunc(f.blocks, func(b social.Block) bool { return b.BlockerID == blocker && b.BlockedID == blocked })
	delete(f.pairs, key(blocker, blocked))
	return nil
}

func (f *Fake) BlocksBetween(_ context.Context, a, b string) (aBlocked, bBlocked bool, err error) {
	return f.blocked(a, b), f.blocked(b, a), nil
}

func (f *Fake) ListBlocks(_ context.Context, blocker string) ([]social.Person, error) {
	mine := slices.DeleteFunc(slices.Clone(f.blocks), func(b social.Block) bool { return b.BlockerID != blocker })
	slices.SortStableFunc(mine, func(a, b social.Block) int { return b.CreatedAt.Compare(a.CreatedAt) })
	out := make([]social.Person, len(mine))
	for i, b := range mine {
		out[i] = f.people[b.BlockedID].person
	}
	return out, nil
}
