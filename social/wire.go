package social

import "time"

// The JSON the routes send and receive, and nothing else: the UI generates
// its TypeScript types from this file alone.

// Visibility is who sees a person's items, or one item's.
type Visibility string

const (
	VisibilityPrivate Visibility = "private"
	VisibilityFriends Visibility = "friends"
	VisibilityPublic  Visibility = "public"
)

// Relation is how a person relates to another, from the viewer's side.
type Relation string

const (
	RelationNone     Relation = "none"
	RelationSelf     Relation = "self"
	RelationFriends  Relation = "friends"
	RelationOutgoing Relation = "outgoing" // the viewer sent a pending request
	RelationIncoming Relation = "incoming" // the viewer received a pending request
	RelationBlocked  Relation = "blocked"  // the viewer blocked them
)

// Codes of the errors the UI translates.
const (
	CodeSelfFriend     = "self_friend"
	CodeSelfBlock      = "self_block"
	CodeUnblockFirst   = "unblock_first"
	CodeCommentEmpty   = "comment_empty"
	CodeCommentTooLong = "comment_too_long" // params: max
	CodeInvalidBody    = "invalid_body"
)

// MaxComment bounds a comment, in characters.
const MaxComment = 1000

// Person is what others see of an account: never its email. Joined is whether
// they signed in to the app yet, a person of the world being there before; nil
// when the store doesn't say, and the UI then shows them as joined.
type Person struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Joined *bool  `json:"joined,omitempty"`
	// Picture names the version of their picture, which its address carries; "" without one.
	Picture string `json:"picture,omitempty"`
	// AvatarID is their id at kipitid, which their generated avatar is drawn from so it is the same in every app;
	// "" for an account that isn't kipitid's, drawn from ID. Never another provider's subject: it may be an email.
	AvatarID string `json:"avatarId,omitempty"`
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

// Comment is a message left on an item.
type Comment struct {
	ID        string    `json:"id"`
	ItemID    string    `json:"-"`
	Author    Person    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
}

// Counts sums up the kudos and comments on an item for one viewer.
type Counts struct {
	Kudos    int  `json:"kudos"`
	Comments int  `json:"comments"`
	Kudoed   bool `json:"kudoed"` // the viewer gave kudos
}

// CommentRequest is the body of a new comment.
type CommentRequest struct {
	Body string `json:"body"`
}
