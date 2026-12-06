package provider

import (
	"context"
	"maps"
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Profile is what a kind of app may do. The set is closed, in code: a client picks one by name ("profile"), and the
// rest of kipitid asks the client's profile, never its id.
type Profile struct {
	// Scopes are the scopes the app may get.
	Scopes []string
	// API is /api/v1: the app reads the world and acts as the user it names, with its secret.
	API bool
	// Poke is a poke URL: kipitid makes requests the app chose.
	Poke bool
	// Consent is the consent screen before the app's first code, and again when it asks for more.
	Consent bool
	// Public is an app without a secret: the API needs one.
	Public bool
	// Refresh is refresh tokens, with offline_access: the app gets tokens while the person is away.
	Refresh bool
}

// Profiles are the profiles, by the name a client gives.
var Profiles = map[string]Profile{
	// Any OpenID Connect app: sign-in only.
	"oidc": {Scopes: []string{"openid", "profile", "email", ScopeGroups, ScopeOfflineAccess}, Consent: true, Public: true, Refresh: true},
	// A first-party kipit app: the kipit scope, the sync and the writes.
	"kipit": {Scopes: []string{"openid", "profile", "email", ScopeGroups, ScopeKipit}, API: true, Poke: true},
}

// ProfileOf is client c's profile. A client without one is kipit, as every client was before profiles (until 1.0,
// when it is refused at start); a name kipitid doesn't know gets nothing.
func ProfileOf(c domain.OIDCClient) Profile {
	if c.Profile == "" {
		return Profiles["kipit"]
	}
	return Profiles[c.Profile]
}

// Allows reports whether the profile may get scope.
func (p Profile) Allows(scope string) bool { return slices.Contains(p.Scopes, scope) }

// CheckApp accepts the secret of a client that may call /api/v1 (CheckSecret); another client's right secret is
// domain.ErrFirstPartyOnly, checked after the secret so that only the app itself learns it.
func (s *Service) CheckApp(ctx context.Context, id, secret string) error {
	c, err := s.Client(ctx, id)
	if err != nil {
		return err
	}
	if !secretOK(c, secret) {
		return ErrWrongSecret
	}
	if !ProfileOf(c).API {
		return domain.ErrFirstPartyOnly
	}
	return nil
}

// World reports whether a kipit app is among the clients: the kipit parts (/api/v1, the changes endpoint, the kipit
// scope, unit and visibility on the account page) are on only then.
func World(clients []domain.OIDCClient) bool {
	return slices.ContainsFunc(clients, func(c domain.OIDCClient) bool { return ProfileOf(c).API })
}

// World is World of the service's clients, those of KIPITID_CLIENTS and those made in the panel: a kipit app made
// in the panel or provisioned turns the kipit parts on without a restart, deleting the last one off.
func (s *Service) World() bool { return s.envWorld || s.panelWorld.Load() }

// LoadWorld reads whether a kipit app was made in the panel: once at start, then after each change of the panel's
// apps.
func (s *Service) LoadWorld(ctx context.Context) error {
	panel, err := s.repos.ListClients(ctx)
	if err == nil {
		s.panelWorld.Store(World(panel))
	}
	return err
}

// AllClients are the apps, those of KIPITID_CLIENTS then those made in the panel: whom to poke.
func (s *Service) AllClients(ctx context.Context) ([]domain.OIDCClient, error) {
	panel, err := s.repos.ListClients(ctx)
	return slices.Concat(slices.Collect(maps.Values(s.clients)), panel), err
}
