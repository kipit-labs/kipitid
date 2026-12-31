package provider

import (
	"context"
	"errors"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Back is the way from the account page back to the app that opened it (/account?from=<client_id>).
type Back struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Back is the way back to app clientID for u: its name and the first of its postLogoutRedirectURIs, a page the
// operator registered for browsers to return to, so the link never goes where a URL says. domain.ErrNotFound for an
// app that isn't one, has no such page, or that u may not sign in to (restricted: its name is for its members).
func (s *Service) Back(ctx context.Context, u domain.User, clientID string) (Back, error) {
	c, err := s.Client(ctx, clientID)
	switch {
	case errors.Is(err, ErrUnknownClient):
		return Back{}, domain.ErrNotFound
	case err != nil:
		return Back{}, err
	case len(c.PostLogoutRedirectURIs) == 0 || !c.Allows(u.Groups):
		return Back{}, domain.ErrNotFound
	}
	return Back{Name: c.DisplayName(), URL: c.PostLogoutRedirectURIs[0]}, nil
}
