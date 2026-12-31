package client

import (
	"time"

	"github.com/kipit-labs/kipitid/social"
)

// The JSON of kipitid's API for apps, under /api/v1 with the app's client credentials. kipitid's server encodes these
// same types.

// The kinds of Event. An app ignores a kind it doesn't know: a newer kipitid may send more.
const (
	EventUserUpserted       = "user.upserted"
	EventUserDeleted        = "user.deleted"
	EventUserBanned         = "user.banned"
	EventSessionsRevoked    = "user.sessions_revoked"
	EventFriendshipUpserted = "friendship.upserted"
	EventFriendshipDeleted  = "friendship.deleted"
	EventBlockUpserted      = "block.upserted"
	EventBlockDeleted       = "block.deleted"
	EventSpaceUpserted      = "space.upserted"
	EventSpaceDeleted       = "space.deleted"
)

// User is a person of the world as every app sees them: never an email (the signed-in person's own comes in their
// ID token).
type User struct {
	// Subject is the user's sub, the key the app keeps them by.
	Subject string `json:"subject"`
	Name    string `json:"name"`
	// Username is the name the person picked to be known by (the preferred_username claim), lower case, "" until
	// picked. It changes when they rename themselves, but never passes to someone else.
	Username string `json:"username,omitempty"`
	// Language is "en", "fr", or "" until picked.
	Language   string            `json:"language"`
	Unit       string            `json:"unit"`
	Visibility social.Visibility `json:"visibility"`
	// Picture is the version of their picture (Client.Picture), "" without one. It changes with the picture.
	Picture string `json:"picture,omitempty"`
	// Banned users may not sign in: the app signs them out.
	Banned bool `json:"banned"`
	// SessionsRevokedAt is the user's last sign-out, of one kipitid session or all: the app signs out what was
	// signed in before it (a snapshot doesn't say which session ended).
	SessionsRevokedAt *time.Time `json:"sessionsRevokedAt,omitempty"`
}

// Friendship is a friend request from Requester to Addressee (subjects), accepted or pending.
type Friendship struct {
	Requester string `json:"requester"`
	Addressee string `json:"addressee"`
	Accepted  bool   `json:"accepted"`
	// CreatedAt and AcceptedAt come from kipitid; an import leaves them out.
	CreatedAt  time.Time  `json:"createdAt,omitzero"`
	AcceptedAt *time.Time `json:"acceptedAt,omitempty"`
}

// Block is Blocker blocking Blocked (subjects), in every app: neither sees anything of the other.
type Block struct {
	Blocker string `json:"blocker"`
	Blocked string `json:"blocked"`
	// CreatedAt comes from kipitid; an import leaves it out.
	CreatedAt time.Time `json:"createdAt,omitzero"`
}

// WithBlocks is the with of GET /api/v1/changes and /snapshot by which an app says it knows blocks. kipitid answers
// blocks only to such an app, in an epoch of its own: an app that comes to know them takes a snapshot, which has them all.
const WithBlocks = "blocks"

// Event is a change, with the row as it is now: User for the user kinds, Friendship for the friendship ones, Block for
// the block ones, Space, with all its members, for the space ones, none once it is gone (a later event says so). Subject
// is the user, the friendship's requester or who blocked; Other its addressee, or who is blocked; a space's has neither,
// but SpaceID.
type Event struct {
	Seq int64 `json:"seq"`
	// At is when it happened.
	At         time.Time   `json:"at"`
	Kind       string      `json:"kind"`
	Subject    string      `json:"subject"`
	Other      string      `json:"other,omitempty"`
	User       *User       `json:"user,omitempty"`
	Friendship *Friendship `json:"friendship,omitempty"`
	Block      *Block      `json:"block,omitempty"`
	SpaceID    string      `json:"spaceId,omitempty"`
	Space      *Space      `json:"space,omitempty"`
	// SID is the kipitid session a user.sessions_revoked ended, the sid of the ID tokens it signed in with; empty
	// when it ended all of them.
	SID string `json:"sid,omitempty"`
}

// Changes answers GET /api/v1/changes?after=<cursor>&with=blocks&spaces=1: the events after it, oldest first. Ask after Cursor next, at
// once while More. A different Epoch than the app's means kipitid's log started over: take a snapshot.
type Changes struct {
	Epoch  string  `json:"epoch"`
	Cursor int64   `json:"cursor"`
	More   bool    `json:"more"`
	Events []Event `json:"events"`
}

// Snapshot answers GET /api/v1/snapshot?with=blocks&spaces=1: every user, friendship, block and space, as of Cursor, and
// every user and space ever deleted. An app deletes those, never one only missing from Users or Spaces.
type Snapshot struct {
	Epoch       string       `json:"epoch"`
	Cursor      int64        `json:"cursor"`
	Users       []User       `json:"users"`
	Friendships []Friendship `json:"friendships"`
	// Blocks is null from a kipitid that doesn't know them yet: the app then keeps its own.
	Blocks []Block `json:"blocks,omitzero"`
	// Spaces and DeletedSpaces, their ids, come only to an app that says spaces=1.
	Spaces        []Space  `json:"spaces,omitempty"`
	Deleted       []string `json:"deleted"`
	DeletedSpaces []string `json:"deletedSpaces,omitempty"`
}

// Theme answers GET /api/v1/theme: the look the app takes from kipitid, every field empty when it takes none. The
// fields are kipitidy's AppTheme, for its themeCSS; an empty one is the app's own.
type Theme struct {
	// Accent and AccentDark are the #rrggbb accents of the light and dark themes, Tint one mixed into backgrounds.
	Accent     string `json:"accent,omitempty"`
	AccentDark string `json:"accentDark,omitempty"`
	Tint       string `json:"tint,omitempty"`
	Radius     string `json:"radius,omitempty"`
	Font       string `json:"font,omitempty"`
	Density    string `json:"density,omitempty"`
}

// FriendshipRequest is the body of the friendship and block writes: From is who acts, To the other person (subjects).
type FriendshipRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ImportRequest is the body of POST /api/v1/import/friendships: the app's friendships between linked users. Done are
// the subjects whose friendships the request completes: kipitid holds those users' friendships from then on, and a
// later import from the app merges no pair both of whose users are done. Linked is the subject the app just linked
// to an existing user of its own: that user's pairs merge though they were done (a resync took the user kipitid
// made in the app for them). Blocks are the app's own between users kipitid knows: they add to kipitid's, done
// or not, and a block of any app wins over a friendship of any other.
type ImportRequest struct {
	Friendships []Friendship `json:"friendships"`
	Blocks      []Block      `json:"blocks,omitempty"`
	Done        []string     `json:"done,omitempty"`
	Linked      string       `json:"linked,omitempty"`
}

// ImportReply says how many friendships and blocks the import changed at kipitid.
type ImportReply struct {
	Merged int `json:"merged"`
}

// APIError is kipitid refusing a call: its status, and its error body. Code is stable; the writes return social's
// errors instead where social has the kind (ErrSelfFriend, ErrSelfBlock, ErrUnblockFirst, ErrNotFound, ErrConflict), and
// the spaces' theirs (spaces.Errors).
type APIError struct {
	Status  int    `json:"-"`
	Message string `json:"error"`
	Code    string `json:"code"`
}

func (e *APIError) Error() string { return "kipitid: " + e.Message }
