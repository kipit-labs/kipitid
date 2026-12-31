// Package spacestest holds the contract every store of spaces passes, and an in-memory one to test code built on spaces.
package spacestest

import (
	"cmp"
	"context"
	"slices"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// Fake is an in-memory spaces.Repo, on the friendships of the social.Repo it is made with. Not safe for concurrent use.
type Fake struct {
	social.Repo
	spaces map[string]spaces.Space
}

func NewFake(friends social.Repo) *Fake {
	return &Fake{Repo: friends, spaces: map[string]spaces.Space{}}
}

// clone shares nothing with s: a change that fails must leave the stored one alone.
func clone(s spaces.Space) spaces.Space {
	s.Members = slices.Clone(s.Members)
	return s
}

func (f *Fake) GetSpace(_ context.Context, id string) (spaces.Space, error) {
	s, ok := f.spaces[id]
	if !ok {
		return spaces.Space{}, social.ErrNotFound
	}
	return clone(s), nil
}

func (f *Fake) PutSpace(_ context.Context, s spaces.Space) error {
	f.spaces[s.ID] = clone(s)
	return nil
}

func (f *Fake) ChangeSpace(ctx context.Context, id string, change func(context.Context, *spaces.Space) error) error {
	s, err := f.GetSpace(ctx, id)
	if err == nil {
		err = change(ctx, &s)
	}
	if err != nil {
		return err
	}
	return f.PutSpace(ctx, s)
}

func (f *Fake) DeleteSpace(_ context.Context, id string) error {
	if _, ok := f.spaces[id]; !ok {
		return social.ErrNotFound
	}
	delete(f.spaces, id)
	return nil
}

// Spaces are all of them, by id.
func (f *Fake) Spaces() []spaces.Space {
	out := []spaces.Space{}
	for _, s := range f.spaces {
		out = append(out, clone(s))
	}
	slices.SortFunc(out, func(a, b spaces.Space) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// DeletePerson takes someone whose account is gone out of every space, as a store does.
func (f *Fake) DeletePerson(personID string) {
	for id, s := range f.spaces {
		if s.RoleOf(personID) == "" {
			continue
		}
		if left, ok := s.Without(personID); ok {
			f.spaces[id] = left
		} else {
			delete(f.spaces, id)
		}
	}
}
