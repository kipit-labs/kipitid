package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/oidc"
)

// A kipit app connects itself to a kipitid that has none: its admin's browser brings the app's request, a kipitid
// admin sees it and approves, and the app's server trades the code with its PKCE verifier for a client of its own.
// The kipit parts turn on without a restart: discovery has the changes endpoint, the app pulls with its new secret and
// is poked. A member can't approve, a denial gives no code, and a code works once.
func TestJourneyConnect(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	pokeURL, poke := pokes(t)
	appURL := strings.TrimSuffix(pokeURL, "/api/kipitid/poke")

	var doc map[string]any
	want(t, "discovery", app.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if doc["kipitid_connect_endpoint"] != issuer+"/connect" || doc["kipitid_changes_endpoint"] != nil {
		t.Fatalf("discovery before = %v", doc)
	}

	const verifier = "connect-verifier-0123456789abcdefghijklmnopqrstuvwxyz"
	q := url.Values{"app_url": {appURL}, "name": {"kipitchat"}, "kind": {"kipitchat"}, "state": {"st"},
		"code_challenge": {oidc.NewSHACodeChallenge(verifier)}}
	want(t, "a member previews", ana.do("GET", "/api/admin/connect?"+q.Encode(), nil, nil), http.StatusForbidden, "admin_only")
	var preview struct {
		Host, ClientID, Poke string
	}
	want(t, "preview", admin.do("GET", "/api/admin/connect?"+q.Encode(), nil, &preview), http.StatusOK)
	if preview.ClientID != "kipitchat" || preview.Poke != pokeURL || !strings.HasPrefix(preview.Host, "127.0.0.1:") {
		t.Fatalf("preview %+v", preview)
	}
	req := map[string]any{"appUrl": appURL, "name": "kipitchat", "kind": "kipitchat", "state": "st", "codeChallenge": q.Get("code_challenge"),
		"clientId": preview.ClientID}
	want(t, "a member approves", ana.do("POST", "/api/admin/connect", req, nil), http.StatusForbidden, "admin_only")

	var back struct{ Redirect string }
	denied := map[string]any{"deny": true}
	for k, v := range req {
		denied[k] = v
	}
	want(t, "deny", admin.do("POST", "/api/admin/connect", denied, &back), http.StatusOK)
	if u, _ := url.Parse(back.Redirect); u.Query().Get("error") != "access_denied" || u.Query().Get("code") != "" {
		t.Errorf("denied: back to %s", back.Redirect)
	}

	want(t, "approve", admin.do("POST", "/api/admin/connect", req, &back), http.StatusOK)
	u, _ := url.Parse(back.Redirect)
	if !strings.HasPrefix(back.Redirect, appURL+"/api/kipitid/connected?") || u.Query().Get("iss") != issuer || u.Query().Get("state") != "st" {
		t.Fatalf("approved: back to %s", back.Redirect)
	}
	code := u.Query().Get("code")

	server := app.client(t) // the app's server: no session, no Origin
	var made struct{ ClientID, ClientSecret string }
	want(t, "exchange", server.do("POST", "/api/connect/token", map[string]string{"code": code, "codeVerifier": verifier}, &made), http.StatusOK)
	if made.ClientID != "kipitchat" || len(made.ClientSecret) < 32 {
		t.Fatalf("made %+v", made)
	}
	want(t, "the code again", server.do("POST", "/api/connect/token", map[string]string{"code": code, "codeVerifier": verifier}, nil),
		http.StatusBadRequest, "connect_code_invalid")

	poked(t, poke, "a connected app")
	want(t, "discovery", app.browser(t).do("GET", "/.well-known/openid-configuration", nil, &doc), http.StatusOK)
	if doc["kipitid_changes_endpoint"] != issuer+"/api/v1/changes" {
		t.Errorf("discovery after = %v", doc)
	}
	var state struct{ World bool }
	ana.do("GET", "/api/auth/state", nil, &state)
	if !state.World {
		t.Error("state says world: false with a kipit app connected")
	}
	chat := app.client(t)
	chat.clientID, chat.secret = made.ClientID, made.ClientSecret
	want(t, "its snapshot", chat.do("GET", "/api/v1/snapshot", nil, nil), http.StatusOK)

	var list []struct{ ID, Profile, Poke string }
	want(t, "the panel lists it", admin.do("GET", "/api/admin/clients", nil, &list), http.StatusOK)
	if len(list) != 1 || list[0].ID != "kipitchat" || list[0].Profile != "kipit" || list[0].Poke != pokeURL {
		t.Errorf("list %+v", list)
	}
	want(t, "delete it", admin.do("DELETE", "/api/admin/clients/kipitchat", nil, nil), http.StatusNoContent)
	want(t, "its snapshot, deleted", chat.do("GET", "/api/v1/snapshot", nil, nil), http.StatusUnauthorized)
}

// Wrong codes count against the address, 30 in 10 minutes; a body that isn't JSON is refused before.
func TestJourneyConnectRefused(t *testing.T) {
	app := newTestApp(t, nil)
	server := app.client(t)
	want(t, "not JSON", server.do("POST", "/api/connect/token", "code=x", nil), http.StatusBadRequest, "invalid_body")
	for range 30 {
		want(t, "a wrong code", server.do("POST", "/api/connect/token", map[string]string{"code": "x", "codeVerifier": "y"}, nil),
			http.StatusBadRequest, "connect_code_invalid")
	}
	want(t, "one too many", server.do("POST", "/api/connect/token", map[string]string{"code": "x", "codeVerifier": "y"}, nil),
		http.StatusTooManyRequests, "too_many_attempts")
}
