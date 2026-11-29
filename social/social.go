// Package social holds the friend and visibility rules every kipit-labs app
// shares: who is whose friend, who sees whose items, and kudos and comments
// on them. Apps bring the storage (Repo, InteractionRepo) and their items.
package social

import (
	"slices"
	"time"
)

// Visibility is who sees a person's items, or one item's.
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityFriends Visibility = "friends"
	VisibilityPublic  Visibility = "public"
)

// Visibilities is every visibility.
var Visibilities = []Visibility{VisibilityPrivate, VisibilityFriends, VisibilityPublic}

func (v Visibility) Valid() bool { return slices.Contains(Visibilities, v) }

// Relation is how a person relates to another, from the viewer's side.
type Relation string

const (
	RelationNone     Relation = "none"
	RelationSelf     Relation = "self"
	RelationFriends  Relation = "friends"
	RelationOutgoing Relation = "outgoing" // the viewer sent a pending request
	RelationIncoming Relation = "incoming" // the viewer received a pending request
)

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

// Person is what others see of an account: never its email.
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Connection is another person linked to the viewer by a friendship. Since is
// when it was accepted, or requested while pending.
type Connection struct {
	Person   Person
	Relation Relation
	Since    time.Time
}

// Connections are the viewer's friends and pending requests.
type Connections struct {
	Friends  []Person `json:"friends"`
	Incoming []Person `json:"incoming"`
	Outgoing []Person `json:"outgoing"`
}

// Profile is a person as a viewer sees them. CanView is whether their items
// show by default (an item's own visibility can still hide or show it).
type Profile struct {
	User       Person     `json:"user"`
	Visibility Visibility `json:"visibility"`
	Relation   Relation   `json:"relation"`
	CanView    bool       `json:"canView"`
}

// RelationReply answers a friend request.
type RelationReply struct {
	Relation Relation `json:"relation"`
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
// their own, friends' and public ones of a friend, public ones of anyone else.
func VisibleTo(r Relation) []Visibility {
	switch r {
	case RelationSelf:
		return Visibilities
	case RelationFriends:
		return []Visibility{VisibilityFriends, VisibilityPublic}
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
