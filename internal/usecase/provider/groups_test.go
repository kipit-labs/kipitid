package provider

import (
	"errors"
	"slices"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin may grant admin and each app's declared groups, nothing else.
func TestGroups(t *testing.T) {
	got := Groups([]domain.OIDCClient{trek, {ID: "jellyfin", Groups: []string{"admin", "user"}}, {ID: "gitea", Groups: []string{"ops"}}})
	if want := []string{"admin", "jellyfin:admin", "jellyfin:user", "gitea:ops"}; !slices.Equal(got, want) {
		t.Errorf("Groups = %v, want %v", got, want)
	}
	if got := Groups(nil); !slices.Equal(got, domain.Groups) || &got[0] == &domain.Groups[0] {
		t.Errorf("Groups(nil) = %v, or not a copy", got)
	}
}

// A restricted app signs in admins and members of one of its groups; others are refused, in the audit log. An app
// not restricted signs in anyone.
func TestRestricted(t *testing.T) {
	jellyfin := domain.OIDCClient{ID: "jellyfin", Profile: "oidc", SkipConsent: true, Groups: []string{"admin", "user"}, Restricted: true,
		Secrets: []string{secret}, RedirectURIs: []string{"https://jelly.example.com/cb"}}
	open := jellyfin
	open.ID, open.Restricted = "open", false
	for name, c := range map[string]struct {
		client  domain.OIDCClient
		groups  []string
		refused bool
	}{
		"in none of its groups":            {jellyfin, nil, true},
		"in another app's group":           {jellyfin, []string{"gitea:user"}, true},
		"in a group it no longer declares": {jellyfin, []string{"jellyfin:old"}, true},
		"in its group":                     {jellyfin, []string{"jellyfin:user"}, false},
		"its admin":                        {jellyfin, []string{"jellyfin:admin"}, false},
		"an admin":                         {jellyfin, []string{"admin"}, false},
		"an app not restricted":            {open, nil, false},
	} {
		s, repos, clk := newService(t)
		s = NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{c.client}, s.log)
		s.now = clk.now
		ana := repos.users["u1"]
		ana.Groups = c.groups
		repos.users["u1"] = ana
		err := signIn(t, s, repos, clk, c.client.ID, false, "openid")
		if refused := errors.Is(err, ErrRestricted); refused != c.refused || !refused && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		logged := slices.ContainsFunc(repos.audit, func(e domain.AuditEvent) bool {
			return e.Kind == domain.AuditAppRefused && e.Email == "ana@b.c" && e.Detail == c.client.ID
		})
		if logged != c.refused {
			t.Errorf("%s: audit %+v", name, repos.audit)
		}
	}
}
