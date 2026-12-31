package domain

import (
	"context"
	"fmt"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/spaces"
)

// EventKind names a change the apps copy: to people, friendships, blocks or shared spaces.
type EventKind string

const (
	EventUserUpserted       EventKind = "user.upserted"
	EventUserDeleted        EventKind = "user.deleted"
	EventUserBanned         EventKind = "user.banned"
	EventSessionsRevoked    EventKind = "user.sessions_revoked"
	EventFriendshipUpserted EventKind = "friendship.upserted"
	EventFriendshipDeleted  EventKind = "friendship.deleted"
	EventBlockUpserted      EventKind = "block.upserted"
	EventBlockDeleted       EventKind = "block.deleted"
	EventSpaceUpserted      EventKind = "space.upserted"
	EventSpaceDeleted       EventKind = "space.deleted"
)

// Friendship is a friendship as kipitid keeps it: social's, with when it was accepted (nil while pending).
type Friendship struct {
	social.Friendship
	AcceptedAt *time.Time
}

// Event is one change of the event log, with the current row it is about: User for the user kinds (nil once the
// user is gone), Friendship for the friendship ones, Block for the block ones and Space, with all its members, for the
// space ones (nil once it is gone). UserID is the user, the friendship's requester or who blocked, "" for a space's;
// OtherID its addressee, or who is blocked.
type Event struct {
	Seq int64
	// At is when it happened: an app signs out what was signed in before a user.sessions_revoked.
	At         time.Time
	Kind       EventKind
	UserID     string
	OtherID    string
	User       *User
	Friendship *Friendship
	Block      *social.Block
	SpaceID    string
	Space      *spaces.Space
	// SessionID is the session a user.sessions_revoked ended, the sid of its ID tokens; "" when it ended them all.
	SessionID string
}

// Changes is a page of the event log after a cursor. Cursor is the seq to ask after next; More, whether more follow.
type Changes struct {
	Epoch  string
	Cursor int64
	More   bool
	Events []Event
}

// Snapshot is every user, friendship, block and space, as of Cursor in Epoch, and the ids of every user and space ever
// deleted: an app deletes those, never one only missing from Users or Spaces (an empty or older kipitid would wipe it).
type Snapshot struct {
	Epoch       string
	Cursor      int64
	Users       []User
	Friendships []Friendship
	Blocks      []social.Block
	Spaces      []spaces.Space
	Deleted     []string
	// DeletedSpaces are the spaces' ids.
	DeletedSpaces []string
}

// Kinds of cursor EventRepository.Changes refuses: older than the log kept (pruned), or naming an event kipitid
// never kept (the log went back: a restore).
var (
	ErrCursorPruned  = fmt.Errorf("%w: the cursor is older than the events kept", ErrGone)
	ErrCursorUnknown = fmt.Errorf("%w: the cursor names no event kipitid kept", ErrGone)
)

// EventRepository is the event log. Its events are written by the same transaction as the change they record.
type EventRepository interface {
	// Changes returns up to limit events after the cursor, an event's seq or a snapshot's cursor; ErrCursorPruned
	// or ErrCursorUnknown when the cursor names no event kept.
	Changes(ctx context.Context, after int64, limit int) (Changes, error)
	Snapshot(ctx context.Context) (Snapshot, error)
	// LatestSeq is the newest event's seq.
	LatestSeq(ctx context.Context) (int64, error)
	// PruneEvents deletes the events written before t, the newest aside.
	PruneEvents(ctx context.Context, before time.Time) error
	// GroupMembers are the groups of everyone in one, by user id: who a restricted app lets in.
	GroupMembers(ctx context.Context) (map[string][]string, error)
	// NewEpoch starts a new epoch of the log: apps holding the old one take a snapshot.
	NewEpoch(ctx context.Context) error
}

// Poker tells an app that people changed: an empty POST to its poke URL.
type Poker interface {
	Poke(ctx context.Context, url string) error
}
