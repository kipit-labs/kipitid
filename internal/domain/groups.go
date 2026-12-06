package domain

import (
	"context"
	"time"
)

// SharedGroup is a group that belongs to no app: any restricted app may let its members in.
type SharedGroup struct {
	Name      string
	CreatedAt time.Time
	// Members is how many people are in it.
	Members int
}

// GroupRepository keeps the shared groups; who is in them goes through SetGroup, as for every group.
type GroupRepository interface {
	// ListSharedGroups returns them by name.
	ListSharedGroups(ctx context.Context) ([]SharedGroup, error)
	// CreateSharedGroup makes an empty group; ErrConflict for a name taken.
	CreateSharedGroup(ctx context.Context, name string, at time.Time) error
	// DeleteSharedGroup deletes the group and takes everyone out of it; ErrNotFound when gone.
	DeleteSharedGroup(ctx context.Context, name string) error
}
