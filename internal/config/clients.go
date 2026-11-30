package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// MinSecretLength is the shortest client secret accepted: long enough that guessing it is hopeless.
const MinSecretLength = 32

// clients reads KIPITID_CLIENTS, a JSON array of domain.OIDCClient, and refuses what would be unsafe to run.
func clients(raw string) ([]domain.OIDCClient, error) {
	if raw == "" {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(raw)))
	dec.DisallowUnknownFields() // a misspelled field would silently drop a setting
	var list []domain.OIDCClient
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("KIPITID_CLIENTS: %w", err)
	}
	seen := map[string]bool{}
	for _, c := range list {
		if err := checkClient(c); err != nil {
			return nil, fmt.Errorf("KIPITID_CLIENTS: client %q: %w", c.ID, err)
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("KIPITID_CLIENTS: client %q is listed twice", c.ID)
		}
		seen[c.ID] = true
	}
	return list, nil
}

func checkClient(c domain.OIDCClient) error {
	if err := provider.CheckClient(c); err != nil {
		return err
	}
	switch {
	case c.Public && !provider.ProfileOf(c).Public:
		return fmt.Errorf(`public is for oidc apps only: set "profile": "oidc"`)
	case c.Public && len(c.Secrets) > 0:
		return fmt.Errorf("a public app has no secret")
	case !c.Public && (len(c.Secrets) == 0 || len(c.Secrets) > 2):
		return fmt.Errorf("needs one secret, or two during a rotation")
	}
	for _, s := range c.Secrets {
		if len(s) < MinSecretLength {
			return fmt.Errorf("a secret must be at least %d characters", MinSecretLength)
		}
	}
	if _, ok := provider.Profiles[c.Profile]; !ok && c.Profile != "" {
		return fmt.Errorf(`profile must be "kipit" or "oidc"`)
	}
	if c.SkipConsent && !provider.ProfileOf(c).Consent {
		return fmt.Errorf("skipConsent is for oidc apps only: kipit apps have no consent screen")
	}
	if c.Poke != "" {
		if u, err := url.Parse(c.Poke); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("poke must be an http(s) URL")
		}
		if !provider.ProfileOf(c).Poke {
			return fmt.Errorf("poke is for kipit apps only")
		}
	}
	return nil
}
