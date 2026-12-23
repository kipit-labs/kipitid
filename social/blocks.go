package social

import (
	"context"
	"time"
)

// Block is one person not wanting anything to do with another, in every app. It goes one way, and hides both from
// each other.
type Block struct {
	BlockerID string
	BlockedID string
	CreatedAt time.Time
}

// RelationHidden is how the person blocked relates to who blocked them: nothing shows, and nothing says why. It never
// leaves the server: as a JSON value it is RelationNone (a map's key would say it).
const RelationHidden Relation = "hidden"

// MarshalText keeps RelationHidden from whoever reads the JSON.
func (r Relation) MarshalText() ([]byte, error) {
	if r == RelationHidden {
		r = RelationNone
	}
	return []byte(r), nil
}

// Block has viewer block other: their friendship or request ends, and nobody is told. Again, it changes nothing.
func (s *Service) Block(ctx context.Context, viewerID, otherID string) error {
	switch viewerID {
	case "":
		return ErrUnauthorized
	case otherID:
		return ErrSelfBlock
	}
	if _, _, err := s.repo.GetPerson(ctx, otherID); err != nil {
		return err
	}
	return s.repo.CreateBlock(ctx, Block{BlockerID: viewerID, BlockedID: otherID, CreatedAt: s.now().UTC()})
}

// Unblock lifts viewer's block of other. It brings no friendship back.
func (s *Service) Unblock(ctx context.Context, viewerID, otherID string) error {
	if viewerID == "" {
		return ErrUnauthorized
	}
	return s.repo.DeleteBlock(ctx, viewerID, otherID)
}

// Blocks are the people viewer blocked, newest first.
func (s *Service) Blocks(ctx context.Context, viewerID string) ([]Person, error) {
	if viewerID == "" {
		return nil, ErrUnauthorized
	}
	return s.repo.ListBlocks(ctx, viewerID)
}

// Blocked is whether either of a and b blocked the other: an app asks before one adds or notifies the other. Its
// answer isn't for them to see.
func (s *Service) Blocked(ctx context.Context, a, b string) (bool, error) {
	if a == "" || b == "" || a == b {
		return false, nil
	}
	ab, ba, err := s.repo.BlocksBetween(ctx, a, b)
	return ab || ba, err
}
