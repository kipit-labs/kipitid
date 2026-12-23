package client

import (
	"context"
	"net/http"
	"net/url"
)

// Picture is subject's picture of that version (User.Picture), a JPEG; social.ErrNotFound once it isn't theirs.
func (c *Client) Picture(ctx context.Context, subject, version string) ([]byte, error) {
	var jpeg []byte
	err := c.call(ctx, http.MethodGet, "/users/"+url.PathEscape(subject)+"/picture/"+url.PathEscape(version), nil, &jpeg)
	return jpeg, err
}

// Picture is the picture of the app's user userID, for socialhttp.Options.Picture.
func (p *Puller) Picture(ctx context.Context, userID, version string) ([]byte, error) {
	subject, err := p.people.Subject(ctx, userID)
	if err != nil {
		return nil, err
	}
	return p.c.Picture(ctx, subject, version)
}
