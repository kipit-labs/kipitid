package main

import (
	"net/http"
	"slices"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
)

// A person picks a username on their account page: the kipit apps get it in the sync, any app as preferred_username
// with the profile scope. It is theirs for good: no one else takes it, even once they renamed themselves.
func TestJourneyUsername(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withGrafana(c) })
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	ana := b.me()
	trek := app.trek(t)
	var snap kipitid.Snapshot
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)

	want(t, "invalid", b.do("PUT", "/api/me/username", map[string]string{"username": "a b"}, nil), http.StatusBadRequest, "invalid_username")
	want(t, "reserved", b.do("PUT", "/api/me/username", map[string]string{"username": "admin"}, nil), http.StatusBadRequest, "username_reserved")
	want(t, "pick", b.do("PUT", "/api/me/username", map[string]string{"username": "Ana"}, nil), http.StatusOK)
	if got := b.me().Username; got != "ana" {
		t.Fatalf("username %q", got)
	}
	evs, _, _ := changes(t, trek, snap.Cursor)
	if kinds(evs) != "user.upserted" || evs[0].Subject != ana.ID {
		t.Errorf("events %+v", evs)
	}
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
	if i := slices.IndexFunc(snap.Users, func(u kipitid.User) bool { return u.Subject == ana.ID }); i < 0 || snap.Users[i].Username != "ana" {
		t.Errorf("the snapshot's users %+v", snap.Users)
	}

	want(t, "taken", admin.do("PUT", "/api/me/username", map[string]string{"username": "ana"}, nil), http.StatusConflict, "username_taken")
	want(t, "rename", b.do("PUT", "/api/me/username", map[string]string{"username": "anna"}, nil), http.StatusOK)
	want(t, "the old one", admin.do("PUT", "/api/me/username", map[string]string{"username": "ana"}, nil), http.StatusConflict, "username_taken")
	if !has(audit(t, admin), "username_changed", "ana@kipitid.test") {
		t.Error("no username_changed in the audit log")
	}

	grafana := app.appAs(t, "grafana", grafanaSecret, "openid", "profile")
	f := newFlow("username")
	tokens, e := exchange(t, grafana, code(t, consent(t, b, authorize(t, b, grafana, f)), f), f)
	if e != "" || tokens.IDTokenClaims.PreferredUsername != "anna" {
		t.Errorf("signed in: %s, %+v", e, tokens.IDTokenClaims)
	}
}
