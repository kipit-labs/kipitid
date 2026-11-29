package main

// OpenID Connect attacks: each test plays one, and kipitid must turn it away.

import (
	"net/http"
	"testing"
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
