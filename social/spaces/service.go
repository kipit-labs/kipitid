package spaces

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/kipit-labs/kipitid/social"
)

// Repo stores the spaces, each whole with its members in order. Deleting an account goes by Space.Without.
type Repo interface {
	// GetSpace returns social.ErrNotFound when there is no such space.
	GetSpace(ctx context.Context, id string) (Space, error)
	// PutSpace stores s, in place of the one with its id if any.
	PutSpace(ctx context.Context, s Space) error
	// ChangeSpace has change edit the space id and stores what it leaves, in one transaction: two changes at once don't
	// undo each other. change's error stores nothing and is returned; social.ErrNotFound when there is no such space.
	// change reads friendships, with the context it is given.
	ChangeSpace(ctx context.Context, id string, change func(context.Context, *Space) error) error
	// DeleteSpace returns social.ErrNotFound when there is no such space.
	DeleteSpace(ctx context.Context, id string) error
	// GetFriendship is social.Repo's.
	GetFriendship(ctx context.Context, a, b string) (social.Friendship, error)
}

// Service keeps the spaces. by is who acts, "" signed out. To someone who isn't in a space, it doesn't exist
// (social.ErrNotFound); a member whose role doesn't allow something gets ErrRole.
type Service struct {
	repo  Repo
	now   func() time.Time
	newID func() string
}

// NewService takes the clock every time it writes comes from, and what makes the spaces' ids.
func NewService(repo Repo, now func() time.Time, newID func() string) *Service {
	return &Service{repo: repo, now: now, newID: newID}
}

// Change is what Edit changes of a space: the fields that are set.
type Change struct {
	Name         *string
	Kind         *Kind
	Starts, Ends *string
	Archived     *bool
}

// Create makes a space of s's name, kind and dates, by its owner, with s's members, friends of theirs. It returns its id.
func (s *Service) Create(ctx context.Context, by string, sp Space) (string, error) {
	if by == "" {
		return "", social.ErrUnauthorized
	}
	out := Space{ID: s.newID(), Name: sp.Name, Kind: sp.Kind, Starts: sp.Starts, Ends: sp.Ends, Members: []Member{{by, Owner}}}
	if err := out.check(); err != nil {
		return "", err
	}
	for _, m := range sp.Members {
		if err := s.setMember(ctx, &out, by, m); err != nil {
			return "", err
		}
	}
	return out.ID, s.repo.PutSpace(ctx, out)
}

// Edit changes the space id: an editor its dates, an owner anything.
func (s *Service) Edit(ctx context.Context, by, id string, c Change) error {
	least := Editor
	if c.Name != nil || c.Kind != nil || c.Archived != nil {
		least = Owner
	}
	return s.change(ctx, by, id, least, func(_ context.Context, sp *Space) error {
		set(&sp.Name, c.Name)
		set(&sp.Kind, c.Kind)
		set(&sp.Starts, c.Starts)
		set(&sp.Ends, c.Ends)
		if c.Archived != nil && *c.Archived != (sp.ArchivedAt != nil) {
			sp.ArchivedAt = nil
			if *c.Archived {
				at := s.now().UTC()
				sp.ArchivedAt = &at
			}
		}
		return sp.check()
	})
}

func set[T any](to *T, v *T) {
	if v != nil {
		*to = *v
	}
}

// SetMember has an owner add a friend of theirs to the space id, or give a member another role.
func (s *Service) SetMember(ctx context.Context, by, id, personID string, role Role) error {
	return s.change(ctx, by, id, Owner, func(ctx context.Context, sp *Space) error {
		return s.setMember(ctx, sp, by, Member{personID, role})
	})
}

// setMember puts m in the space. Someone who blocked by, or whom by blocked, is no friend of theirs, so isn't added; the
// answer is the one about any stranger, and gives no block away.
func (s *Service) setMember(ctx context.Context, sp *Space, by string, m Member) error {
	if !slices.Contains([]Role{Owner, Editor, Viewer}, m.Role) {
		return ErrMemberRole
	}
	if i := sp.at(m.PersonID); i >= 0 {
		sp.Members[i].Role = m.Role
		if !sp.owned() {
			return ErrLastOwner
		}
		return nil
	}
	f, err := s.repo.GetFriendship(ctx, by, m.PersonID)
	if err != nil && !errors.Is(err, social.ErrNotFound) {
		return err
	}
	if err != nil || !f.Accepted {
		return ErrNotFriend
	}
	if len(sp.Members) >= MaxMembers {
		return ErrFull
	}
	sp.Members = append(sp.Members, m)
	return nil
}

// RemoveMember has an owner take anyone out of the space id, and anyone leave it. The last owner makes someone else one
// first, or deletes it.
func (s *Service) RemoveMember(ctx context.Context, by, id, personID string) error {
	least := Owner
	if by == personID {
		least = Viewer
	}
	return s.change(ctx, by, id, least, func(_ context.Context, sp *Space) error {
		i := sp.at(personID)
		if i < 0 {
			return social.ErrNotFound
		}
		sp.Members = slices.Delete(sp.Members, i, i+1)
		if !sp.owned() {
			return ErrLastOwner
		}
		return nil
	})
}

// Delete has an owner delete the space id. What the apps keep in it is theirs to keep.
func (s *Service) Delete(ctx context.Context, by, id string) error {
	if by == "" {
		return social.ErrUnauthorized
	}
	sp, err := s.repo.GetSpace(ctx, id)
	if err == nil {
		err = may(sp, by, Owner)
	}
	if err != nil {
		return err
	}
	return s.repo.DeleteSpace(ctx, id)
}

func (s *Service) change(ctx context.Context, by, id string, least Role, do func(context.Context, *Space) error) error {
	if by == "" {
		return social.ErrUnauthorized
	}
	return s.repo.ChangeSpace(ctx, id, func(ctx context.Context, sp *Space) error {
		if err := may(*sp, by, least); err != nil {
			return err
		}
		return do(ctx, sp)
	})
}

// may is nil when by's role in the space is least or more.
func may(sp Space, by string, least Role) error {
	roles := []Role{Viewer, Editor, Owner}
	switch has := slices.Index(roles, sp.RoleOf(by)); {
	case has < 0:
		return social.ErrNotFound
	case has < slices.Index(roles, least):
		return ErrRole
	}
	return nil
}
