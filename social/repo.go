package social

import (
	"context"
	"time"
)

// Repo stores people and their friendships: one friendship per pair, found
// from either side.
type Repo interface {
	BlockRepo
	// GetPerson returns a person and the visibility of their items;
	// ErrNotFound when there is none.
	GetPerson(ctx context.Context, id string) (Person, Visibility, error)
	// GetFriendship returns the friendship between a and b in either direction;
	// ErrNotFound when there is none.
	GetFriendship(ctx context.Context, a, b string) (Friendship, error)
	// CreateFriendship stores f with its CreatedAt; ErrConflict when the pair has one,
	// either way round.
	CreateFriendship(ctx context.Context, f Friendship) error
	// AcceptFriendship accepts the pending request from requester to addressee;
	// ErrNotFound when there is no such request.
	AcceptFriendship(ctx context.Context, requesterID, addresseeID string, at time.Time) error
	// DeleteFriendship removes the friendship between a and b in either direction;
	// ErrNotFound when there is none.
	DeleteFriendship(ctx context.Context, a, b string) error
	// ListConnections returns the user's friends and pending requests,
	// newest first, without the requests of people they blocked.
	ListConnections(ctx context.Context, userID string) ([]Connection, error)
}

// BlockRepo stores who blocked whom. It is part of Repo, so that no app upgrades without it.
type BlockRepo interface {
	// CreateBlock stores b, a no-op when it is there, and deletes the pair's friendship or request, in one transaction.
	CreateBlock(ctx context.Context, b Block) error
	// DeleteBlock deletes blocker's block of blocked, not the other way round, and the request blocked sent meanwhile,
	// in one transaction; ErrNotFound when there is no such block.
	DeleteBlock(ctx context.Context, blockerID, blockedID string) error
	// BlocksBetween reports whether a blocked b, and b blocked a.
	BlocksBetween(ctx context.Context, a, b string) (aBlocked, bBlocked bool, err error)
	// ListBlocks returns the people blocker blocked, newest first.
	ListBlocks(ctx context.Context, blockerID string) ([]Person, error)
}

// InteractionRepo stores the kudos and comments on an app's items, in the
// app's own tables.
type InteractionRepo interface {
	// InteractionCounts returns the kudos and comments on each item, as viewer sees
	// them (ListComments); an item with none is left out.
	InteractionCounts(ctx context.Context, viewerID string, itemIDs []string) (map[string]Counts, error)
	// AddKudos is a no-op when the user already gave kudos.
	AddKudos(ctx context.Context, itemID, userID string, at time.Time) error
	// RemoveKudos is a no-op when the user gave none.
	RemoveKudos(ctx context.Context, itemID, userID string) error
	// ListComments returns an item's comments with their authors, oldest
	// first, as viewer ("" signed out) sees them: without those whose author
	// has a block, either way round, with the viewer or with the item's owner.
	// Their own always show, or their absence would tell them.
	ListComments(ctx context.Context, viewerID, itemID string) ([]Comment, error)
	// CreateComment stores c (author by Author.ID, with its CreatedAt), sets
	// its id and returns it with its author's name.
	CreateComment(ctx context.Context, c Comment) (Comment, error)
	// GetComment returns ErrNotFound unless the comment is on that item.
	GetComment(ctx context.Context, itemID, id string) (Comment, error)
	// DeleteComment returns ErrNotFound when there is no such comment.
	DeleteComment(ctx context.Context, id string) error
}
