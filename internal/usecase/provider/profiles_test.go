package provider

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A client says its profile; one that doesn't is kipit, as every client was before profiles. A name kipitid doesn't
// know (config refuses it) gets nothing.
func TestProfileOf(t *testing.T) {
	for _, c := range []struct {
		profile   string
		api, poke bool
		kipit     bool
	}{
		{"kipit", true, true, true},
		{"", true, true, true},
		{"oidc", false, false, false},
		{"admin", false, false, false},
	} {
		p := ProfileOf(domain.OIDCClient{Profile: c.profile})
		if p.API != c.api || p.Poke != c.poke || p.Allows(ScopeKipit) != c.kipit {
			t.Errorf("%q: %+v", c.profile, p)
		}
		if known := c.profile != "admin"; p.Allows(ScopeGroups) != known || p.Allows("openid") != known {
			t.Errorf("%q: standard scopes %+v", c.profile, p)
		}
	}
}

// Only a kipit client's secret opens /api/v1: an oidc client's right secret is first_party_only, a wrong one stays
// wrong, so the answer says nothing of the profile to whoever lacks the secret.
func TestCheckApp(t *testing.T) {
	grafana := domain.OIDCClient{ID: "grafana", Profile: "oidc", Secrets: []string{secret}, RedirectURIs: trek.RedirectURIs}
	s := NewService(newFakeRepos(), fakeCrypt{"k"}, []domain.OIDCClient{trek, grafana}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.CheckApp(context.Background(), "trek", secret); err != nil {
		t.Errorf("kipit client: %v", err)
	}
	isErr(t, "oidc client", s.CheckApp(context.Background(), "grafana", secret), domain.ErrFirstPartyOnly)
	isErr(t, "oidc client, wrong secret", s.CheckApp(context.Background(), "grafana", "guess"), ErrWrongSecret)
	isErr(t, "unknown client", s.CheckApp(context.Background(), "fit", secret), ErrUnknownClient)
}

// The kipit parts are on when at least one client is kipit.
func TestWorld(t *testing.T) {
	grafana := domain.OIDCClient{ID: "grafana", Profile: "oidc"}
	for _, c := range []struct {
		clients []domain.OIDCClient
		want    bool
	}{
		{nil, false},
		{[]domain.OIDCClient{grafana}, false},
		{[]domain.OIDCClient{grafana, trek}, true},
		{[]domain.OIDCClient{{ID: "fit", Profile: "kipit"}}, true},
	} {
		if got := NewService(newFakeRepos(), fakeCrypt{"k"}, c.clients, nil).World(); got != c.want {
			t.Errorf("%+v: World = %v", c.clients, got)
		}
	}
}
