package provider

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The way back to an app is a page the operator registered for it, never one the link names; an app that isn't
// one, has no such page, or that the person may not sign in to has none.
func TestBack(t *testing.T) {
	gallery := domain.OIDCClient{ID: "gallery", Profile: "oidc", Name: "Gallery", RedirectURIs: []string{"https://gallery.example.com/cb"},
		PostLogoutRedirectURIs: []string{"https://gallery.example.com/", "https://gallery.example.com/bye"}}
	vault := domain.OIDCClient{ID: "vault", Profile: "oidc", Restricted: true, Groups: []string{"user"},
		RedirectURIs: []string{"https://vault.example.com/cb"}, PostLogoutRedirectURIs: []string{"https://vault.example.com/"}}
	plain := trek // no post-logout page
	for name, c := range map[string]struct {
		client string
		groups []string
		want   Back
	}{
		"an app":                            {"gallery", nil, Back{Name: "Gallery", URL: "https://gallery.example.com/"}},
		"an app without a name":             {"vault", []string{"vault:user"}, Back{Name: "vault", URL: "https://vault.example.com/"}},
		"a restricted app, not a member":    {"vault", nil, Back{}},
		"an app without a post-logout page": {"trek", nil, Back{}},
		"no such app":                       {"nope", nil, Back{}},
		"a panel app":                       {"wiki", nil, Back{Name: "wiki", URL: "https://wiki.example.com/"}},
	} {
		s, repos, _ := newService(t)
		s = NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{plain, gallery, vault}, s.log)
		repos.clients["wiki"] = domain.OIDCClient{ID: "wiki", Profile: "oidc", PostLogoutRedirectURIs: []string{"https://wiki.example.com/"}}
		u := domain.User{Account: accounts.Account{ID: "u1", Groups: c.groups}}
		got, err := s.Back(ctx, u, c.client)
		if c.want == (Back{}) {
			isErr(t, name, err, domain.ErrNotFound)
		} else if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	s, repos, _ := newService(t)
	repos.fail["GetClient"] = true
	_, err := s.Back(ctx, domain.User{Account: accounts.Account{ID: "u1"}}, "wiki")
	isErr(t, "storage down", err, errStorage)
}
