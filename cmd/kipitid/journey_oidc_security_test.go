package main

// OpenID Connect attacks: each test plays one, and kipitid must turn it away.

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// A sign-in request belongs to the browser that started it: someone else's browser, signed in, opening it gets no
// code (the attacker would have a victim sign in to the attacker's request, or the other way round).
func TestJourneyOIDCRequestBoundToBrowser(t *testing.T) {
	app := newTestApp(t, withClients)
	app.setUp(t)
	party := app.app(t, appSecret)
	attacker := app.browser(t)
	f := newFlow("bound")
	id := authorize(t, attacker, party, f).Query().Get("authRequest")
	if id == "" {
		t.Fatal("no request id")
	}

	victim := app.browser(t)
	victim.signIn("admin@kipitid.test")
	res, err := victim.http.Get(issuer + "/oidc/login?id=" + id)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || res.Header.Get("Location") != "" {
		t.Errorf("another browser opening the request: %d to %s", res.StatusCode, res.Header.Get("Location"))
	}

	attacker.signIn("admin@kipitid.test")
	code(t, attacker.follow(issuer+"/oidc/login?id="+id), f)
}

// postToken posts a token request form from c's address, returning the status.
func (c *client) postToken(form url.Values) int {
	c.t.Helper()
	res, err := c.http.Post(issuer+"/oidc/token", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
	if err != nil {
		c.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

// Someone hammering the token endpoint is stopped after a few refusals, and fills the audit log only with
// refusals of real apps: a made-up client_id is nobody's to look into.
func TestJourneyOIDCTokenRefusals(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	b := app.browser(t)
	tries, refused := 0, 0
	for ; refused < 100; refused++ {
		form := url.Values{"grant_type": {"authorization_code"}, "code": {"guess"}, "client_id": {"ghost-" + strings.Repeat("x", refused)},
			"client_secret": {"x"}}
		if refused%2 == 0 {
			form.Set("client_id", "trek")
		}
		status := b.postToken(form)
		if status == http.StatusTooManyRequests {
			break
		}
		if status != http.StatusUnauthorized && status != http.StatusBadRequest {
			t.Fatalf("refusal %d: %d", refused, status)
		}
		tries += 1 - refused%2
	}
	if refused == 100 {
		t.Fatal("100 refusals and still going")
	}

	var events []domain.AuditEvent
	admin.do("GET", "/api/admin/audit", nil, &events)
	n := 0
	for _, e := range events {
		if e.Kind == domain.AuditTokenRefused {
			n++
			if !strings.HasPrefix(e.Detail, "trek: ") {
				t.Errorf("recorded: %q", e.Detail)
			}
		}
	}
	if n != tries {
		t.Errorf("%d refusals recorded, want trek's %d", n, tries)
	}
}
