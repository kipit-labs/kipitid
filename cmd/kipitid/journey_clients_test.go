package main

import (
	"net/http"
	"testing"
)

type panelClient struct {
	ID      string
	Env     bool
	Secrets int
}

// An admin adds an app in the panel (KIPITID_SECRET_KEY on is enough): its secret, shown once, signs people in; a new
// secret works alongside the old one until the rotation ends; deleted, the app and its grants are gone. Apps of
// KIPITID_CLIENTS are listed, read-only. The account page links back to an app by the page registered for it. Each step is in the audit log; a member can do none of it.
func TestJourneyPanelClient(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	want(t, "a member lists apps", ana.do("GET", "/api/admin/clients", nil, nil), http.StatusForbidden, "admin_only")
	settings := map[string]any{"name": "Wiki", "redirectURIs": []string{callback}, "skipConsent": true}
	var made struct {
		Client panelClient
		Secret string
	}
	want(t, "add", admin.do("POST", "/api/admin/clients", withID("wiki", settings), &made), http.StatusCreated)
	if made.Client.ID != "wiki" || made.Client.Env || made.Secret == "" {
		t.Fatalf("made %+v", made)
	}
	want(t, "an env app's id", admin.do("POST", "/api/admin/clients", withID("trek", settings), nil), http.StatusConflict, "client_taken")
	want(t, "change an env app", admin.do("PUT", "/api/admin/clients/trek", settings, nil), http.StatusForbidden, "env_client")
	want(t, "a bad redirect", admin.do("PUT", "/api/admin/clients/wiki", map[string]any{"redirectURIs": []string{"http://wiki.example.com/cb"}}, nil),
		http.StatusBadRequest, "invalid_redirect")
	var list []panelClient
	want(t, "list", admin.do("GET", "/api/admin/clients", nil, &list), http.StatusOK)
	if len(list) != 2 || list[0].ID != "trek" || !list[0].Env || list[1].ID != "wiki" || list[1].Env {
		t.Fatalf("list %+v", list)
	}

	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	signIn := func(secret, name string) string {
		t.Helper()
		f := newFlow(name)
		_, e := exchange(t, app.appAs(t, "wiki", secret, "openid"), code(t, authorize(t, b, app.appAs(t, "wiki", secret, "openid"), f), f), f)
		return e
	}
	if e := signIn(made.Secret, "first"); e != "" {
		t.Fatalf("sign in with the panel's secret: %s", e)
	}
	var rotated struct{ Secret string }
	want(t, "rotate", admin.do("POST", "/api/admin/clients/wiki/secret", map[string]any{}, &rotated), http.StatusOK)
	for name, secret := range map[string]string{"old": made.Secret, "new": rotated.Secret} {
		if e := signIn(secret, name); e != "" {
			t.Errorf("during the rotation, the %s secret: %s", name, e)
		}
	}
	want(t, "end the rotation", admin.do("DELETE", "/api/admin/clients/wiki/old-secret", nil, nil), http.StatusNoContent)
	if e := signIn(made.Secret, "after"); e == "" {
		t.Errorf("the old secret after the rotation: %q", e)
	}

	var apps []grantedApp
	if b.do("GET", "/api/me/apps", nil, &apps); len(apps) != 1 || apps[0].Name != "Wiki" {
		t.Fatalf("Ana's apps %+v", apps)
	}
	// The account page opened from an app links back to the page registered for it, if it has one.
	var back struct{ Name, URL string }
	if want(t, "back to trek", b.do("GET", "/api/me/back/trek", nil, &back), http.StatusOK); back.Name != "trek" || back.URL != signedOutTo {
		t.Errorf("back to trek: %+v", back)
	}
	want(t, "back to an app without a page", b.do("GET", "/api/me/back/wiki", nil, nil), http.StatusNotFound, "not_found")
	want(t, "delete", admin.do("DELETE", "/api/admin/clients/wiki", nil, nil), http.StatusNoContent)
	want(t, "delete twice", admin.do("DELETE", "/api/admin/clients/wiki", nil, nil), http.StatusNotFound, "not_found")
	if b.do("GET", "/api/me/apps", nil, &apps); len(apps) != 0 {
		t.Errorf("a deleted app's grant: %+v", apps)
	}
	evs := audit(t, admin)
	for _, kind := range []string{"client_created", "client_secret_rotated", "client_updated", "client_deleted"} {
		if !has(evs, kind, "") {
			t.Errorf("no %s in the audit log", kind)
		}
	}
}

func withID(id string, settings map[string]any) map[string]any {
	out := map[string]any{"id": id}
	for k, v := range settings {
		out[k] = v
	}
	return out
}
