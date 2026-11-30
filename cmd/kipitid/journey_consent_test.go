package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// consentRequest is the request id of the consent screen the browser was sent to, at.
func consentRequest(t *testing.T, at *url.URL) string {
	t.Helper()
	id := at.Query().Get("authRequest")
	if at.Host != "kipitid.test" || at.Path != "/consent" || id == "" {
		t.Fatalf("sent to %s, not the consent screen", at)
	}
	return id
}

// answer posts the consent screen's answer for request id from origin, as the web app does, and returns where kipitid
// sends the browser ("" when refused).
func answer(t *testing.T, b *client, id, origin string, deny bool) (int, string) {
	t.Helper()
	form := url.Values{"id": {id}}
	if deny {
		form.Set("deny", "1")
	}
	req, _ := http.NewRequestWithContext(context.Background(), "POST", issuer+"/oidc/consent", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", origin)
	res, err := b.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var r struct{ Redirect string }
	_ = json.NewDecoder(res.Body).Decode(&r)
	return res.StatusCode, r.Redirect
}

// consent allows the app on the consent screen at, and follows the browser back to the app.
func consent(t *testing.T, b *client, at *url.URL) *url.URL {
	t.Helper()
	status, to := answer(t, b, consentRequest(t, at), issuer, false)
	if status != http.StatusOK || !strings.HasPrefix(to, "/oidc/login?id=") {
		t.Fatalf("consent: %d %q", status, to)
	}
	return b.follow(issuer + to)
}

type grantedApp struct {
	ID, Name     string
	Scopes       []string
	SkipsConsent bool
}

// An app that isn't a kipit app gets its first code once the person allowed it, on a screen naming the app and where
// its code goes; denied, the app hears access_denied. Allowed once, the next sign-ins don't ask, until the app asks
// for more, says prompt=consent, or the person takes it back from their account page (then prompt=none hears
// consent_required). An app that skips consent gets its grant recorded without asking, listed and revocable too.
func TestJourneyOIDCConsent(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) {
		withClients(c)
		withGrafana(c)
		c.Clients = append(c.Clients, domain.OIDCClient{ID: "immich", Profile: "oidc", SkipConsent: true, Secrets: []string{grafanaSecret},
			RedirectURIs: []string{callback}})
	})
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	grafana := app.appAs(t, "grafana", grafanaSecret, "openid", "email")
	f := newFlow("consent")

	at := authorize(t, b, grafana, f)
	id := consentRequest(t, at)
	var screen struct {
		App, Host string
		Scopes    []string
	}
	want(t, "screen", b.do("GET", "/oidc/consent?id="+id, nil, &screen), http.StatusOK)
	if screen.App != "Grafana" || screen.Host != "localhost" || !slices.Equal(screen.Scopes, []string{"email", "openid"}) {
		t.Errorf("screen = %+v", screen)
	}
	if status, to := answer(t, b, id, "http://evil.test", false); status != http.StatusForbidden || to != "" {
		t.Errorf("allowed from another site: %d %q", status, to)
	}
	for _, deny := range []bool{false, true} {
		if status, to := answer(t, b, "01JDZ0000000000000000000ZZ", issuer, deny); status != http.StatusBadRequest || to != "" {
			t.Errorf("answer to a request gone (deny %v): %d %q", deny, status, to)
		}
	}
	want(t, "screen in another browser", app.browser(t).do("GET", "/oidc/consent?id="+id, nil, nil), http.StatusUnauthorized)
	status, to := answer(t, b, id, issuer, true)
	denied, _ := url.Parse(to)
	if q := denied.Query(); status != http.StatusOK || denied.Path != "/callback" || q.Get("error") != "access_denied" ||
		q.Get("state") != f.state || q.Get("iss") != issuer {
		t.Fatalf("denied: %d %s", status, to)
	}

	tokens, e := exchange(t, grafana, code(t, consent(t, b, authorize(t, b, grafana, f)), f), f)
	if e != "" || tokens.IDTokenClaims.Email != "ana@kipitid.test" {
		t.Fatalf("allowed: %v %s", tokens, e)
	}
	code(t, authorize(t, b, grafana, f), f)
	none := rp.AuthURLOpt(rp.WithPromptURLParam("none"))
	code(t, authorize(t, b, grafana, f, none), f)
	consentRequest(t, authorize(t, b, grafana, f, rp.AuthURLOpt(rp.WithPromptURLParam("consent"))))
	more := app.appAs(t, "grafana", grafanaSecret, "openid", "email", "profile")
	code(t, consent(t, b, authorize(t, b, more, f)), f)

	immich := app.appAs(t, "immich", grafanaSecret, "openid")
	code(t, authorize(t, b, immich, f), f)
	var apps []grantedApp
	want(t, "apps", b.do("GET", "/api/me/apps", nil, &apps), http.StatusOK)
	if len(apps) != 2 || apps[0].ID != "immich" || !apps[0].SkipsConsent || apps[1].Name != "Grafana" || apps[1].SkipsConsent ||
		!slices.Equal(apps[1].Scopes, []string{"email", "openid", "profile"}) {
		t.Fatalf("apps = %+v", apps)
	}
	if want(t, "the admin's apps", admin.do("GET", "/api/me/apps", nil, &apps), http.StatusOK); len(apps) != 0 {
		t.Errorf("Ana's grants listed to the admin: %+v", apps)
	}
	want(t, "revoke", b.do("DELETE", "/api/me/apps/grafana", nil, nil), http.StatusNoContent)
	want(t, "revoke twice", b.do("DELETE", "/api/me/apps/grafana", nil, nil), http.StatusNotFound, "not_found")
	if at := authorize(t, b, grafana, f, none); at.Path != "/callback" || at.Query().Get("error") != "consent_required" {
		t.Errorf("prompt=none after revoking: sent to %s", at)
	}
	consentRequest(t, authorize(t, b, grafana, f))
	code(t, authorize(t, b, app.app(t, appSecret), f), f) // a kipit app never asks

	evs := audit(t, admin)
	var granted, revoked []string
	for _, e := range evs {
		switch e.Kind {
		case "consent_granted":
			granted = append(granted, e.Detail)
		case "consent_revoked":
			revoked = append(revoked, e.Detail)
		}
	}
	if want := []string{"immich: openid, skipped", "grafana: email openid profile", "grafana: email openid"}; !slices.Equal(granted, want) ||
		!slices.Equal(revoked, []string{"grafana"}) || !has(evs, "consent_revoked", "ana@kipitid.test") {
		t.Errorf("audit: granted %q, revoked %q", granted, revoked)
	}
}
