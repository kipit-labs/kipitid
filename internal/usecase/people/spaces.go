package people

import (
	"context"

	"github.com/kipit-labs/kipitid/social/spaces"
)

// CreateSpace makes a space of from's, with their friends, and returns its id.
func (s *Service) CreateSpace(ctx context.Context, from string, sp spaces.Space) (string, error) {
	if err := s.acting(ctx, from); err != nil {
		return "", err
	}
	return s.spaces.Create(ctx, from, sp)
}

// EditSpace has from, an owner or for its dates an editor, change the space id.
func (s *Service) EditSpace(ctx context.Context, from, id string, c spaces.Change) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.spaces.Edit(ctx, from, id, c)
}

// SetSpaceMember has from, an owner, add their friend to to the space id, or change to's role there.
func (s *Service) SetSpaceMember(ctx context.Context, from, id, to string, role spaces.Role) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.spaces.SetMember(ctx, from, id, to, role)
}

// RemoveSpaceMember has from, an owner, take to out of the space id; or from leave it, when to is from.
func (s *Service) RemoveSpaceMember(ctx context.Context, from, id, to string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.spaces.RemoveMember(ctx, from, id, to)
}

// DeleteSpace has from, an owner, delete the space id. Each app keeps what it has in it.
func (s *Service) DeleteSpace(ctx context.Context, from, id string) error {
	if err := s.acting(ctx, from); err != nil {
		return err
	}
	return s.spaces.Delete(ctx, from, id)
}
