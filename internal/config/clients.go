package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// MinSecretLength is the shortest client secret accepted: long enough that guessing it is hopeless.
const MinSecretLength = 32

// clientID names an app: it starts the app's groups ("<id>:admin"), so no colon or space. A group's name is the same.
var clientID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// maxGroups bounds the groups an app declares.
const maxGroups = 20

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
	if !clientID.MatchString(c.ID) {
		return fmt.Errorf("id must be lowercase letters, digits, - or _")
	}
	if len(c.Secrets) == 0 || len(c.Secrets) > 2 {
		return fmt.Errorf("needs one secret, or two during a rotation")
	}
	for _, s := range c.Secrets {
		if len(s) < MinSecretLength {
			return fmt.Errorf("a secret must be at least %d characters", MinSecretLength)
		}
	}
	if len(c.RedirectURIs) == 0 {
		return fmt.Errorf("needs a redirect URI")
	}
	for _, uris := range [][]string{c.RedirectURIs, c.PostLogoutRedirectURIs} {
		for _, u := range uris {
			if err := checkRedirect(u); err != nil {
				return fmt.Errorf("%s: %w", u, err)
			}
		}
	}
	if _, ok := provider.Profiles[c.Profile]; !ok && c.Profile != "" {
		return fmt.Errorf(`profile must be "kipit" or "oidc"`)
	}
	if utf8.RuneCountInString(c.Name) > 80 {
		return fmt.Errorf("name takes up to 80 characters")
	}
	if c.SkipConsent && !provider.ProfileOf(c).Consent {
		return fmt.Errorf("skipConsent is for oidc apps only: kipit apps have no consent screen")
	}
	if len(c.Groups) > maxGroups {
		return fmt.Errorf("groups takes up to %d names", maxGroups)
	}
	for i, g := range c.Groups {
		if !clientID.MatchString(g) {
			return fmt.Errorf("group %q: a name must be lowercase letters, digits, - or _", g)
		}
		if slices.Contains(c.Groups[:i], g) {
			return fmt.Errorf("group %q is listed twice", g)
		}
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

// checkRedirect allows absolute https URLs, and http on this machine only, never with a fragment.
func checkRedirect(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("must be an absolute URL without a fragment")
	}
	switch {
	case u.Scheme == "https":
		return nil
	case u.Scheme == "http" && isLocal(u.Hostname()):
		return nil
	}
	return fmt.Errorf("must be https (http only on localhost)")
}

func isLocal(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
