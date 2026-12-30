package main

import (
	"context"
	"net/http"
	"testing"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin has an app wear this server's theme: the app, running the client module, gets it at its next sync, without
// the server's name, follows its changes, and loses it once switched off. Off is how it starts.
func TestJourneySharedTheme(t *testing.T) {
	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{
			{ID: "fit", Profile: "kipit", Secrets: []string{appSecret}, RedirectURIs: []string{"https://fit.test" + kipitid.CallbackPath}},
			{ID: "grafana", Profile: "oidc", Secrets: []string{appSecret}, RedirectURIs: []string{"https://grafana.test/cb"}}}
		cfg.SecretKey = secretKey
	})
	admin := app.setUp(t)
	people := newFitPeople()
	c := kipitid.New(kipitid.Config{Issuer: issuer, ClientID: "fit", ClientSecret: appSecret, AppURL: "https://fit.test",
		HTTPClient: &http.Client{Transport: app.transport()}}, &fitApp{})
	puller := c.Puller(people, people.repo)
	synced := func(what string, want kipitid.Theme) {
		t.Helper()
		if err := puller.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
		if got := puller.Theme(); got != want {
			t.Errorf("%s: %+v, want %+v", what, got, want)
		}
	}
	brand := func(accent string) {
		t.Helper()
		want(t, "brand", admin.do("PUT", "/api/admin/branding", map[string]string{"name": "Acme ID", "accent": accent, "font": "serif"}, nil), http.StatusOK)
	}
	themed := func() bool {
		var list []struct {
			ID    string
			Theme bool
		}
		want(t, "the apps", admin.do("GET", "/api/admin/clients", nil, &list), http.StatusOK)
		return list[0].ID == "fit" && list[0].Theme
	}
	theme := func(id string, on bool) response {
		return admin.do("PUT", "/api/admin/clients/"+id+"/theme", map[string]bool{"on": on}, nil)
	}

	brand("#0b5394")
	synced("off to start with", kipitid.Theme{})
	want(t, "an app that isn't a kipit app", theme("grafana", true), http.StatusBadRequest, "invalid")
	want(t, "an unknown app", theme("nope", true), http.StatusNotFound, "not_found")
	want(t, "on", theme("fit", true), http.StatusNoContent)
	if !themed() {
		t.Error("the panel doesn't say it is on")
	}
	synced("on", kipitid.Theme{Accent: "#0b5394", Font: "serif"})
	brand("#2e6b34")
	synced("changed", kipitid.Theme{Accent: "#2e6b34", Font: "serif"})
	want(t, "off", theme("fit", false), http.StatusNoContent)
	synced("off", kipitid.Theme{})
	if themed() || !has(audit(t, admin), "client_updated", "") {
		t.Error("still on in the panel, or no client_updated event")
	}
}
