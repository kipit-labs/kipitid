package provider

import (
	"slices"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// ErrRestricted refuses a sign-in to a restricted app to someone in none of its groups.
var ErrRestricted = domain.Coded(domain.ErrForbidden, "app_restricted", "this account may not sign in to this app: ask an admin")

// Groups are the groups an admin may put people in: admin, then each app's declared groups (<client>:<name>).
func Groups(clients []domain.OIDCClient) []string {
	groups := slices.Clone(domain.Groups)
	for _, c := range clients {
		for _, name := range c.Groups {
			groups = append(groups, c.Group(name))
		}
	}
	return groups
}

// allowed reports whether u may sign in to c: anyone unless c is restricted, then admins and members of its groups.
func allowed(c domain.OIDCClient, u domain.User) bool {
	return !c.Restricted || u.IsAdmin() || slices.ContainsFunc(c.Groups, func(name string) bool { return slices.Contains(u.Groups, c.Group(name)) })
}
