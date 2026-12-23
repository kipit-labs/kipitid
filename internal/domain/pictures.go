package domain

import (
	"context"
	"time"
)

// PictureStore keeps the people's pictures, JPEGs, by name.
type PictureStore interface {
	Put(ctx context.Context, name string, jpeg []byte) error
	// Get returns ErrNotFound without one of that name.
	Get(ctx context.Context, name string) ([]byte, error)
	// Delete is a no-op without one of that name.
	Delete(ctx context.Context, name string) error
}

// PictureRepository says who has which picture, and which are nobody's.
type PictureRepository interface {
	// StalePicture has name deleted once due, unless SetPicture gives it to someone before.
	StalePicture(ctx context.Context, name string, due time.Time) error
	// SetPicture gives the user the picture name, and token for its public address; "" for none. The one they had is
	// stale.
	SetPicture(ctx context.Context, userID, name, token string) error
	// PictureByToken is the name of the picture whose address has token; ErrNotFound without one.
	PictureByToken(ctx context.Context, token string) (string, error)
	// DuePictures are the stale pictures due by now, the first due first; some of them when there are many.
	DuePictures(ctx context.Context, now time.Time) ([]string, error)
	// ForgetPicture takes name off the stale ones, once deleted.
	ForgetPicture(ctx context.Context, name string) error
}
