package provider

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrConsentRequired is a sign-in to an app the person hasn't let know what it asks: the consent screen first, or
// consent_required for prompt=none.
var ErrConsentRequired = errors.New("the person hasn't granted the app what it asks")

// consented checks that u granted the app of r its scopes, and again since r was made when it asked (prompt=consent).
// Apps without consent (kipit) need nothing; one that skips it gets its grant recorded here, without asking.
func (s *Service) consented(ctx context.Context, c domain.OIDCClient, r domain.AuthRequest, u domain.User) error {
	if !ProfileOf(c).Consent {
		return nil
	}
	g, err := s.repos.GetGrant(ctx, u.ID, c.ID)
	if err != nil && !domain.IsKind(err, domain.ErrNotFound) {
		return err
	}
	covered := err == nil && !slices.ContainsFunc(r.Scopes, func(sc string) bool { return !slices.Contains(g.Scopes, sc) })
	switch {
	case c.SkipConsent && !covered:
		return s.grant(ctx, u, c, g, r.Scopes, ", skipped")
	case c.SkipConsent:
		return nil
	case !covered || r.PromptConsent && g.At.Before(r.CreatedAt):
		return ErrConsentRequired
	}
	return nil
}

// Consent records that u, signed in on the browser that made request id, grants its app the scopes it asks. The
// request then completes as any other.
func (s *Service) Consent(ctx context.Context, id, browser string, u domain.User) error {
	r, err := s.AuthRequest(ctx, id, browser)
	if err != nil {
		return err
	}
	c, err := s.Client(ctx, r.ClientID)
	if err != nil || !ProfileOf(c).Consent {
		return err
	}
	g, err := s.repos.GetGrant(ctx, u.ID, c.ID)
	if err != nil && !domain.IsKind(err, domain.ErrNotFound) {
		return err
	}
	return s.grant(ctx, u, c, g, r.Scopes, "")
}

// grant adds scopes to u's grant old of app c, now.
func (s *Service) grant(ctx context.Context, u domain.User, c domain.OIDCClient, old domain.Grant, scopes []string, how string) error {
	all := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(old.Scopes), scopes...))))
	if err := s.repos.SaveGrant(ctx, domain.Grant{UserID: u.ID, ClientID: c.ID, Scopes: all, At: s.now()}); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditConsentGranted, Email: u.Email, Detail: c.ID + ": " + strings.Join(all, " ") + how})
	return nil
}

// ConsentScreen is what the consent screen shows of request id: the app, the host its code goes to (a client named
// after another app shows there), and the scopes.
type ConsentScreen struct {
	App    string   `json:"app"`
	Host   string   `json:"host"`
	Scopes []string `json:"scopes"`
}

// ConsentScreen is the screen of request id, to the browser that made it.
func (s *Service) ConsentScreen(ctx context.Context, id, browser string) (ConsentScreen, error) {
	r, err := s.AuthRequest(ctx, id, browser)
	if err != nil {
		return ConsentScreen{}, err
	}
	host := ""
	if u, err := url.Parse(r.RedirectURI); err == nil {
		host = u.Host
	}
	c, err := s.Client(ctx, r.ClientID)
	return ConsentScreen{App: c.DisplayName(), Host: host, Scopes: r.Scopes}, err
}

// App is an app a person granted, on their account page.
type App struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Scopes []string  `json:"scopes"`
	At     time.Time `json:"grantedAt"`
	// SkipsConsent: the app records its grant at each sign-in without asking, so revoking it lasts until the next.
	SkipsConsent bool `json:"skipsConsent"`
}

// Apps are the apps u granted, newest first. An app gone from the clients keeps its id as its name.
func (s *Service) Apps(ctx context.Context, u domain.User) ([]App, error) {
	gs, err := s.repos.ListGrants(ctx, u.ID)
	apps := make([]App, len(gs))
	for i, g := range gs {
		c, cerr := s.Client(ctx, g.ClientID)
		if errors.Is(cerr, ErrUnknownClient) {
			c.ID = g.ClientID
		} else if cerr != nil {
			return nil, cerr
		}
		apps[i] = App{ID: g.ClientID, Name: c.DisplayName(), Scopes: g.Scopes, At: g.At, SkipsConsent: c.SkipConsent}
	}
	return apps, err
}

// RevokeApp takes back u's grant of app clientID: its next sign-in asks again. domain.ErrNotFound if there was none.
func (s *Service) RevokeApp(ctx context.Context, u domain.User, clientID string) error {
	if err := s.repos.DeleteGrant(ctx, u.ID, clientID); err != nil {
		return err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditConsentRevoked, Email: u.Email, Detail: clientID})
	return nil
}
