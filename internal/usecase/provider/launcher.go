package provider

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// OpenApp is an app on someone's Apps page: where it opens, and the hash of its logo, "" when no admin gave it one.
type OpenApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
	Logo string `json:"logo,omitempty"`
}

// OpenApps are the apps u may sign in to, by name. An app without a page to open isn't one of them.
func (s *Service) OpenApps(ctx context.Context, u domain.User) ([]OpenApp, error) {
	clients, err := s.AllClients(ctx)
	if err != nil {
		return nil, err
	}
	logos, err := s.repos.ListClientLogos(ctx)
	if err != nil {
		return nil, err
	}
	out := []OpenApp{}
	for _, c := range clients {
		if page := pageOf(c); page != "" && c.Allows(u.Groups) {
			out = append(out, OpenApp{ID: c.ID, Name: c.DisplayName(), URL: page, Logo: logos[c.ID]})
		}
	}
	slices.SortFunc(out, func(a, b OpenApp) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// pageOf is where a browser opens the app: the page set for it, else the first web page it sends people to after
// signing out ("" without one: a phone's app may have only its own scheme).
func pageOf(c domain.OIDCClient) string {
	if c.URL != "" {
		return c.URL
	}
	for _, u := range c.PostLogoutRedirectURIs {
		if webURL(u) {
			return u
		}
	}
	return ""
}

// ClientLogo is the logo (PNG) of an app u may sign in to, and its hash.
func (s *Service) ClientLogo(ctx context.Context, u domain.User, id string) ([]byte, string, error) {
	c, err := s.Client(ctx, id)
	if errors.Is(err, ErrUnknownClient) || err == nil && !c.Allows(u.Groups) {
		return nil, "", auth.ErrNoLogo
	}
	if err != nil {
		return nil, "", err
	}
	logo, hash, err := s.repos.GetClientLogo(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return nil, "", auth.ErrNoLogo
	}
	return logo, hash, err
}

// SetClientLogo gives the app id a logo, cleaned as the instance's is; any app, KIPITID_CLIENTS' too.
func (s *Service) SetClientLogo(ctx context.Context, me domain.User, id string, data []byte) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	logo, hash, err := auth.CleanLogo(data)
	if err != nil {
		return err
	}
	return s.changeClientLogo(ctx, me, id, logo, hash, "logo")
}

// RemoveClientLogo takes the app's logo away.
func (s *Service) RemoveClientLogo(ctx context.Context, me domain.User, id string) error {
	if !me.IsAdmin() {
		return domain.ErrNotAdmin
	}
	return s.changeClientLogo(ctx, me, id, nil, "", "logo removed")
}

func (s *Service) changeClientLogo(ctx context.Context, me domain.User, id string, logo []byte, hash, detail string) error {
	if _, err := s.Client(ctx, id); errors.Is(err, ErrUnknownClient) {
		return domain.ErrNotFound
	} else if err != nil {
		return err
	}
	if err := s.repos.SetClientLogo(ctx, id, logo, hash); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientUpdated, Actor: me.Email, Detail: id + ": " + detail})
	return nil
}
