package main

import (
	"net/http"
	"slices"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// An app declares its groups and an admin puts people in them; a restricted app signs in only admins and its
// groups' members. Someone else is sent to a kipitid page saying why (the app hears nothing; with prompt=none,
// access_denied), in the audit log; once in one of its groups, they sign in and the app sees the group.
func TestJourneyRestrictedApp(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) {
		c.Clients = []domain.OIDCClient{{ID: "jellyfin", Profile: "oidc", Name: "Jellyfin", SkipConsent: true, Restricted: true,
			Groups: []string{"admin", "user"}, Secrets: []string{grafanaSecret}, RedirectURIs: []string{callback}}}
		c.SecretKey = secretKey
	})
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	var groups []string
	want(t, "groups", admin.do("GET", "/api/admin/groups", nil, &groups), http.StatusOK)
	if !slices.Equal(groups, []string{"admin", "jellyfin:admin", "jellyfin:user"}) {
		t.Fatalf("groups = %v", groups)
	}
	want(t, "a member lists the groups", ana.do("GET", "/api/admin/groups", nil, nil), http.StatusForbidden, "admin_only")

	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	jellyfin := app.appAs(t, "jellyfin", grafanaSecret, "openid", "groups")
	f, none := newFlow("restricted"), rp.AuthURLOpt(rp.WithPromptURLParam("none"))
	at := authorize(t, b, jellyfin, f)
	if at.Host != "kipitid.test" || at.Path != "/no-access" || at.Query().Get("authRequest") == "" {
		t.Fatalf("refused: sent to %s", at)
	}
	var screen struct{ App string }
	if want(t, "the page names the app", b.do("GET", "/oidc/consent?id="+at.Query().Get("authRequest"), nil, &screen), http.StatusOK); screen.App != "Jellyfin" {
		t.Errorf("screen = %+v", screen)
	}
	if at := authorize(t, b, jellyfin, f, none); at.Path != "/callback" || at.Query().Get("error") != "access_denied" {
		t.Errorf("prompt=none: sent to %s", at)
	}
	evs := audit(t, admin)
	if !has(evs, string(domain.AuditAppRefused), "ana@kipitid.test") {
		t.Errorf("no app_refused in %+v", evs)
	}

	id := ana.me().ID
	want(t, "an undeclared group", admin.do("PUT", "/api/admin/users/"+id+"/groups/jellyfin:nope", nil, nil), http.StatusBadRequest, "unknown_group")
	want(t, "add to jellyfin:user", admin.do("PUT", "/api/admin/users/"+id+"/groups/jellyfin:user", nil, nil), http.StatusNoContent)
	tokens, e := exchange(t, jellyfin, code(t, authorize(t, b, jellyfin, f), f), f)
	if e != "" {
		t.Fatal(e)
	}
	if got := tokens.IDTokenClaims.Claims["groups"]; !slices.Equal(anys(got), []string{"jellyfin:user"}) {
		t.Errorf("groups claim = %v", got)
	}
}

// anys is a JSON array of strings, as claims decode.
func anys(v any) []string {
	list, _ := v.([]any)
	out := make([]string, len(list))
	for i, s := range list {
		out[i], _ = s.(string)
	}
	return out
}
