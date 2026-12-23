// Package social holds the friend and visibility rules every kipit-labs app
// shares: who is whose friend, who sees whose items, and kudos and comments
// on them. Apps bring the storage (Repo, InteractionRepo) and their items.
package social

import (
	"slices"
	"time"
)

// Visibilities is every visibility.
var Visibilities = []Visibility{VisibilityPrivate, VisibilityFriends, VisibilityPublic}

func (v Visibility) Valid() bool { return slices.Contains(Visibilities, v) }

// Friendship is a request from Requester to Addressee, accepted or not.
type Friendship struct {
	RequesterID string
	AddresseeID string
	Accepted    bool
	CreatedAt   time.Time
}

// RelationFor returns the friendship as seen by viewer.
func (f Friendship) RelationFor(viewer string) Relation {
	switch {
	case f.Accepted:
		return RelationFriends
	case f.RequesterID == viewer:
		return RelationOutgoing
	default:
		return RelationIncoming
	}
}

// Connection is another person linked to the viewer by a friendship. Since is
// when it was accepted, or requested while pending.
type Connection struct {
	Person   Person
	Relation Relation
	Since    time.Time
}

// Item is what the rules need of an app's item (a hike, a workout).
type Item struct {
	ID      string
	OwnerID string
	// Visibility is the item's own; "" follows its owner's.
	Visibility Visibility
	// Participants are people tagged on it: it also shows to whoever may see
	// one of them, as kipitrek's shared hikes do.
	Participants []string
}

// VisibleTo returns the visibilities a viewer with that relation sees: all of
// their own, friends' and public ones of a friend, public ones of anyone else;
// none, not even public, with a block either way round.
func VisibleTo(r Relation) []Visibility {
	switch r {
	case RelationSelf:
		return Visibilities
	case RelationFriends:
		return []Visibility{VisibilityFriends, VisibilityPublic}
	case RelationBlocked, RelationHidden:
		return nil
	}
	return []Visibility{VisibilityPublic}
}

// CanView reports whether a viewer with relation r sees an item of
// visibility v.
func CanView(v Visibility, r Relation) bool { return slices.Contains(VisibleTo(r), v) }

// EffectiveVisibility is an item's own visibility, or its owner's when it
// has none.
func EffectiveVisibility(item, owner Visibility) Visibility {
	if item == "" {
		return owner
	}
	return item
}
