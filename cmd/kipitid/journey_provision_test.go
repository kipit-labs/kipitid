package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

const provisionSecret = "journey-provision-secret-0123456789abcdef"

func withProvision(c *config.Config) { c.ProvisionSecret = provisionSecret }

// kipitiny links a kipit app to a kipitid that has none: it provisions a client from the app's URL with
// KIPITID_PROVISION_SECRET. The kipit parts turn on without a restart: discovery has the changes endpoint, the app
// pulls with its new secret and is poked, the panel shows it as provisioned. Deleting it the same way turns it off;
// an app made in the panel can't be deleted so.
func TestJourneyProvision(t *testing.T) {
	app := newTestApp(t, withProvision)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	pokeURL, poke := pokes(t)
	appURL := strings.TrimSuffix(pokeURL, "/api/kipitid/poke")

	var doc map[string]any
	want(t, "discovery", app.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if doc["kipitid_changes_endpoint"] != nil {
		t.Fatalf("discovery before = %v", doc)
	}

	tool := app.client(t) // kipitiny: no session, no Origin
	tool.bearer = provisionSecret
	var made struct{ ClientID, ClientSecret string }
	want(t, "provision", tool.do("POST", "/api/provision/clients", map[string]string{"profile": "kipit", "clientId": "kipitchat",
		"name": "kipitchat", "appUrl": appURL}, &made), http.StatusCreated)
	if made.ClientID != "kipitchat" || len(made.ClientSecret) < 32 {
		t.Fatalf("made %+v", made)
	}

	poked(t, poke, "a provisioned app")
	want(t, "discovery", app.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if doc["kipitid_changes_endpoint"] != issuer+"/api/v1/changes" {
		t.Errorf("discovery after = %v", doc)
	}
	var state struct{ World bool }
	ana.do("GET", "/api/auth/state", nil, &state)
	if !state.World {
		t.Error("state says world: false with a kipit app provisioned")
	}
	chat := app.client(t)
	chat.clientID, chat.secret = made.ClientID, made.ClientSecret
	want(t, "its snapshot", chat.do("GET", "/api/v1/snapshot", nil, nil), http.StatusOK)

	var got struct {
		Profile, Poke string
		Provisioned   bool
	}
	want(t, "get it", tool.do("GET", "/api/provision/clients/kipitchat", nil, &got), http.StatusOK)
	if got.Profile != "kipit" || got.Poke != pokeURL || !got.Provisioned {
		t.Errorf("got %+v", got)
	}
	var list []struct {
		ID          string
		Provisioned bool
	}
	want(t, "the panel lists it", admin.do("GET", "/api/admin/clients", nil, &list), http.StatusOK)
	if len(list) != 1 || list[0].ID != "kipitchat" || !list[0].Provisioned {
		t.Errorf("list %+v", list)
	}

	want(t, "a panel app", admin.do("POST", "/api/admin/clients", map[string]any{"id": "wiki", "redirectURIs": []string{"https://wiki.example.com/cb"}}, nil),
		http.StatusCreated)
	want(t, "delete a panel app", tool.do("DELETE", "/api/provision/clients/wiki", nil, nil), http.StatusForbidden, "not_provisioned")

	want(t, "delete it", tool.do("DELETE", "/api/provision/clients/kipitchat", nil, nil), http.StatusNoContent)
	want(t, "delete it again", tool.do("DELETE", "/api/provision/clients/kipitchat", nil, nil), http.StatusNoContent)
	want(t, "its snapshot, deleted", chat.do("GET", "/api/v1/snapshot", nil, nil), http.StatusUnauthorized)
	doc = nil // a fresh map: decoding into the old one would keep its keys
	want(t, "discovery", app.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if doc["kipitid_changes_endpoint"] != nil {
		t.Errorf("discovery after deleting = %v", doc)
	}
}

// Without KIPITID_PROVISION_SECRET the routes aren't there. With it, wrong secrets count against the address, 30 in
// 10 minutes, and go to the audit log.
func TestJourneyProvisionRefused(t *testing.T) {
	off := newTestApp(t, nil).client(t)
	off.bearer = provisionSecret
	want(t, "off", off.do("POST", "/api/provision/clients", map[string]string{}, nil), http.StatusNotFound, "not_found")

	app := newTestApp(t, withProvision)
	admin := app.setUp(t)
	tool := app.client(t)
	want(t, "not JSON", tool.do("POST", "/api/provision/clients", "profile=kipit", nil), http.StatusBadRequest, "invalid_body")
	tool.bearer = "wrong"
	for range 30 {
		want(t, "a wrong secret", tool.do("GET", "/api/provision/clients/trek", nil, nil), http.StatusUnauthorized, "provision_refused")
	}
	tool.bearer = provisionSecret
	want(t, "one too many", tool.do("GET", "/api/provision/clients/trek", nil, nil), http.StatusTooManyRequests, "too_many_attempts")

	var audit []struct{ Kind string }
	want(t, "the audit log", admin.do("GET", "/api/admin/audit?kind=provision_refused", nil, &audit), http.StatusOK)
	if len(audit) == 0 || audit[0].Kind != "provision_refused" {
		t.Error("no provision_refused in the audit log")
	}
}
