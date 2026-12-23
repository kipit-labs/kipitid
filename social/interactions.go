package social

import (
	"context"
	"strings"
	"unicode/utf8"
)

// Interactions are kudos and comments on items, for whoever may see them;
// anyone else finds nothing.
type Interactions struct {
	svc  *Service
	repo InteractionRepo
}

func NewInteractions(svc *Service, repo InteractionRepo) *Interactions {
	return &Interactions{svc: svc, repo: repo}
}

// visible returns ErrNotFound unless viewer may see the item.
func (in *Interactions) visible(ctx context.Context, viewerID string, it Item) error {
	ok, err := in.svc.CanViewItem(ctx, viewerID, it)
	if err == nil && !ok {
		return ErrNotFound
	}
	return err
}

// write is visible, for a signed-in viewer.
func (in *Interactions) write(ctx context.Context, viewerID string, it Item) error {
	if viewerID == "" {
		return ErrUnauthorized
	}
	return in.visible(ctx, viewerID, it)
}

// Counts returns the kudos and comments on items the caller already shows
// viewer; an item with none is left out.
func (in *Interactions) Counts(ctx context.Context, viewerID string, itemIDs []string) (map[string]Counts, error) {
	return in.repo.InteractionCounts(ctx, viewerID, itemIDs)
}

// SetKudos gives or takes back viewer's kudos.
func (in *Interactions) SetKudos(ctx context.Context, viewerID string, it Item, on bool) error {
	if err := in.write(ctx, viewerID, it); err != nil {
		return err
	}
	if on {
		return in.repo.AddKudos(ctx, it.ID, viewerID, in.svc.now().UTC())
	}
	return in.repo.RemoveKudos(ctx, it.ID, viewerID)
}

// Comments returns the item's comments, oldest first.
func (in *Interactions) Comments(ctx context.Context, viewerID string, it Item) ([]Comment, error) {
	if err := in.visible(ctx, viewerID, it); err != nil {
		return nil, err
	}
	return in.repo.ListComments(ctx, viewerID, it.ID)
}

// Comment leaves viewer's comment, trimmed.
func (in *Interactions) Comment(ctx context.Context, viewerID string, it Item, body string) (Comment, error) {
	if err := in.write(ctx, viewerID, it); err != nil {
		return Comment{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return Comment{}, ErrCommentEmpty
	}
	if utf8.RuneCountInString(body) > MaxComment {
		return Comment{}, ErrCommentTooLong
	}
	return in.repo.CreateComment(ctx, Comment{ItemID: it.ID, Author: Person{ID: viewerID}, Body: body, CreatedAt: in.svc.now().UTC()})
}

// DeleteComment removes a comment: its author and the item's owner may.
func (in *Interactions) DeleteComment(ctx context.Context, viewerID string, it Item, commentID string) error {
	if err := in.write(ctx, viewerID, it); err != nil {
		return err
	}
	c, err := in.repo.GetComment(ctx, it.ID, commentID)
	if err != nil {
		return err
	}
	if c.Author.ID != viewerID && it.OwnerID != viewerID {
		return ErrNotFound
	}
	return in.repo.DeleteComment(ctx, commentID)
}
