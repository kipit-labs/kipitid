package main

import (
	"slices"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// An app taking only second factors sends a session without one to kipitid's second-factor page (prompt=none hears
// interaction_required): an account without a factor sets one up there, which the session then has, and the request
// goes on to the app, whose ID token says so. A session with one goes straight through.
func TestJourneyMFAApp(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) {
		c.Clients = []domain.OIDCClient{{ID: "vault", Profile: "oidc", Name: "Vault", SkipConsent: true, MFA: true,
			Secrets: []string{grafanaSecret}, RedirectURIs: []string{callback}}}
		c.SecretKey = secretKey
	})
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	vault := app.appAs(t, "vault", grafanaSecret, "openid")
	f, none := newFlow("mfa-app"), rp.AuthURLOpt(rp.WithPromptURLParam("none"))
	if at := authorize(t, b, vault, f, none); at.Path != "/callback" || at.Query().Get("error") != "interaction_required" {
		t.Errorf("prompt=none: sent to %s", at)
	}
	at := authorize(t, b, vault, f)
	if at.Host != "kipitid.test" || at.Path != "/second-factor" || at.Query().Get("authRequest") == "" {
		t.Fatalf("a password session: sent to %s", at)
	}

	app.enroll(t, b)
	at = b.follow(issuer + "/oidc/login?id=" + at.Query().Get("authRequest"))
	tokens, e := exchange(t, vault, code(t, at, f), f)
	if e != "" {
		t.Fatal(e)
	}
	amr, _ := tokens.IDTokenClaims.Claims["amr"].([]any)
	if acr := tokens.IDTokenClaims.Claims["acr"]; acr != provider.ACRMFA || !slices.Contains(amr, any("mfa")) {
		t.Errorf("acr %v, amr %v", acr, amr)
	}

	other := app.browser(t)
	other.signIn("ana@kipitid.test") // the password, then the second step
	code(t, authorize(t, other, vault, newFlow("mfa-app")), newFlow("mfa-app"))
}
