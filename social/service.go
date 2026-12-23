package social

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Service keeps friendships and decides who sees whose items. A viewer id of
// "" is someone signed out.
type Service struct {
	repo Repo
	now  func() time.Time
}

// NewService takes the clock every time it writes comes from (time.Now
// outside tests).
func NewService(repo Repo, now func() time.Time) *Service { return &Service{repo: repo, now: now} }

// Relation is how viewer relates to other. A block comes before any friendship: RelationBlocked for who blocked,
// RelationHidden for the other.
func (s *Service) Relation(ctx context.Context, viewerID, otherID string) (Relation, error) {
	switch viewerID {
	case otherID:
		return RelationSelf, nil
	case "":
		return RelationNone, nil
	}
	blocked, hidden, err := s.repo.BlocksBetween(ctx, viewerID, otherID)
	switch {
	case err != nil:
		return "", err
	case blocked:
		return RelationBlocked, nil
	case hidden:
		return RelationHidden, nil
	}
	return s.friendship(ctx, viewerID, otherID)
}

func (s *Service) friendship(ctx context.Context, viewerID, otherID string) (Relation, error) {
	f, err := s.repo.GetFriendship(ctx, viewerID, otherID)
	if errors.Is(err, ErrNotFound) {
		return RelationNone, nil
	}
	if err != nil {
		return "", err
	}
	return f.RelationFor(viewerID), nil
}

// Profile is a person as viewer sees them. Signed out, only a profile whose
// items show is found. To someone they blocked, a person looks like one who isn't
// their friend and shows nothing.
func (s *Service) Profile(ctx context.Context, viewerID, id string) (Profile, error) {
	p, v, err := s.repo.GetPerson(ctx, id)
	if err != nil {
		return Profile{}, err
	}
	rel, err := s.Relation(ctx, viewerID, id)
	if err != nil {
		return Profile{}, err
	}
	switch rel {
	case RelationBlocked:
		v = VisibilityPrivate
	case RelationHidden:
		v = VisibilityPrivate
		if rel, err = s.friendship(ctx, viewerID, id); err != nil { // a request they sent since
			return Profile{}, err
		}
	}
	canView := CanView(v, rel)
	if viewerID == "" && !canView {
		return Profile{}, ErrNotFound
	}
	return Profile{User: p, Visibility: v, Relation: rel, CanView: canView}, nil
}

// CanView reports whether viewer may see owner's items that follow the
// owner's visibility; nobody sees an unknown owner's.
func (s *Service) CanView(ctx context.Context, viewerID, ownerID string) (bool, error) {
	return s.canSee(ctx, viewerID, ownerID, "")
}

// CanViewItem reports whether viewer may see the item, through its owner or
// anyone tagged on it. With a block between viewer and its owner, only if viewer is on it too.
func (s *Service) CanViewItem(ctx context.Context, viewerID string, it Item) (bool, error) {
	if viewerID != "" && viewerID != it.OwnerID && !slices.Contains(it.Participants, viewerID) {
		if blocked, err := s.Blocked(ctx, viewerID, it.OwnerID); blocked || err != nil {
			return false, err
		}
	}
	for _, id := range append([]string{it.OwnerID}, it.Participants...) {
		ok, err := s.canSee(ctx, viewerID, id, it.Visibility)
		if ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

func (s *Service) canSee(ctx context.Context, viewerID, personID string, item Visibility) (bool, error) {
	_, v, err := s.repo.GetPerson(ctx, personID)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	rel, err := s.Relation(ctx, viewerID, personID)
	return err == nil && CanView(EffectiveVisibility(item, v), rel), err
}

// Connections are viewer's friends and pending requests, newest first.
func (s *Service) Connections(ctx context.Context, viewerID string) (Connections, error) {
	if viewerID == "" {
		return Connections{}, ErrUnauthorized
	}
	cs, err := s.repo.ListConnections(ctx, viewerID)
	if err != nil {
		return Connections{}, err
	}
	out := Connections{Friends: []Person{}, Incoming: []Person{}, Outgoing: []Person{}}
	for _, c := range cs {
		switch c.Relation {
		case RelationFriends:
			out.Friends = append(out.Friends, c.Person)
		case RelationIncoming:
			out.Incoming = append(out.Incoming, c.Person)
		case RelationOutgoing:
			out.Outgoing = append(out.Outgoing, c.Person)
		}
	}
	return out, nil
}

// AddFriend sends a friend request, or accepts the one the other person sent. To someone who blocked viewer, it stays
// pending and only viewer sees it.
func (s *Service) AddFriend(ctx context.Context, viewerID, otherID string) (Relation, error) {
	switch viewerID {
	case "":
		return "", ErrUnauthorized
	case otherID:
		return "", ErrSelfFriend
	}
	if _, _, err := s.repo.GetPerson(ctx, otherID); err != nil {
		return "", err
	}
	if blocked, _, err := s.repo.BlocksBetween(ctx, viewerID, otherID); err != nil {
		return "", err
	} else if blocked {
		return "", ErrUnblockFirst
	}
	// Twice at most: a conflict on Create means the other side asked at the
	// same time, and the second Get finds their request.
	for range 2 {
		f, err := s.repo.GetFriendship(ctx, viewerID, otherID)
		if errors.Is(err, ErrNotFound) {
			err = s.repo.CreateFriendship(ctx, Friendship{RequesterID: viewerID, AddresseeID: otherID, CreatedAt: s.now().UTC()})
			if errors.Is(err, ErrConflict) {
				continue
			}
			if err != nil {
				return "", err
			}
			return RelationOutgoing, nil
		}
		if err != nil {
			return "", err
		}
		if f.RelationFor(viewerID) == RelationIncoming {
			if err := s.repo.AcceptFriendship(ctx, otherID, viewerID, s.now().UTC()); err != nil {
				return "", err
			}
			return RelationFriends, nil
		}
		return f.RelationFor(viewerID), nil
	}
	return "", ErrConflict
}

// RemoveFriend unfriends, cancels a sent request or declines a received one.
func (s *Service) RemoveFriend(ctx context.Context, viewerID, otherID string) error {
	if viewerID == "" {
		return ErrUnauthorized
	}
	return s.repo.DeleteFriendship(ctx, viewerID, otherID)
}
