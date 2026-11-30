package provider

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// clientName names an app: it starts the app's groups ("<id>:admin"), so no colon or space. A group's name is the same.
var clientName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

const (
	// MaxClientName bounds the name people see an app called.
	MaxClientName = 80
	// MaxGroups bounds the groups an app declares.
	MaxGroups = 20
)

var (
	ErrClientID       = domain.Coded(domain.ErrInvalid, "invalid_client_id", "an app's id takes lowercase letters, digits, - and _, up to 64")
	ErrNoRedirect     = domain.Coded(domain.ErrInvalid, "redirect_required", "an app needs a redirect URI")
	ErrRedirect       = domain.Coded(domain.ErrInvalid, "invalid_redirect", "a redirect URI is absolute, https (http on localhost only), without a fragment or user")
	ErrClientNameLong = domain.Coded(domain.ErrInvalid, "client_name_too_long", "an app's name takes up to 80 characters")
	ErrGroupName      = domain.Coded(domain.ErrInvalid, "invalid_group_name", "a group's name takes lowercase letters, digits, - and _, once each, up to 20 groups")
)

// CheckClient refuses a client whose id, redirect URIs, name or groups would be unsafe or ambiguous, wherever it
// comes from: KIPITID_CLIENTS (config checks the rest) or the admin panel.
func CheckClient(c domain.OIDCClient) error {
	if !clientName.MatchString(c.ID) {
		return ErrClientID
	}
	if len(c.RedirectURIs) == 0 {
		return ErrNoRedirect
	}
	for _, u := range slices.Concat(c.RedirectURIs, c.PostLogoutRedirectURIs) {
		if !redirectOK(u) {
			return fmt.Errorf("%s: %w", u, ErrRedirect)
		}
	}
	if utf8.RuneCountInString(c.Name) > MaxClientName {
		return ErrClientNameLong
	}
	if len(c.Groups) > MaxGroups {
		return ErrGroupName
	}
	for i, g := range c.Groups {
		if !clientName.MatchString(g) || slices.Contains(c.Groups[:i], g) {
			return fmt.Errorf("group %q: %w", g, ErrGroupName)
		}
	}
	return nil
}

// redirectOK allows absolute https URLs, and http on this machine only, never with a fragment or a user.
func redirectOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Fragment != "" || u.User != nil {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && isLocal(u.Hostname())
}

func isLocal(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
