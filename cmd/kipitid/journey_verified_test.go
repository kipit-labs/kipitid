package main

import (
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// An app learns an email is verified once kipitid knows it reaches its owner: an invite sent by email and accepted.
// The same invite's link copied by the admin and handed over verifies nothing, nor does the first admin's setup.
// (A provider's verified email making an account: TestJourneyExternalProvider.)
func TestJourneyVerifiedEmails(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withMail(c) })
	admin := app.setUp(t)
	var inv struct{ EmailSent, Emailed bool }
	want(t, "emailed invite", admin.do("POST", "/api/admin/invites", map[string]any{"email": "ana@kipitid.test", "send": true}, &inv), http.StatusCreated)
	if !inv.EmailSent || !inv.Emailed {
		t.Fatalf("invite = %+v", inv)
	}
	ana := app.client(t)
	want(t, "accept the emailed invite", ana.do("POST", "/api/invites/accept",
		map[string]string{"token": tokenIn(t, app.lastLink(t, "ana@kipitid.test")), "name": "Ana", "username": fresh(), "password": password}, nil), http.StatusCreated)
	app.join(t, admin, "bo@kipitid.test", "Bo") // the link, copied

	party := app.app(t, appSecret)
	for email, verified := range map[string]bool{"ana@kipitid.test": true, "bo@kipitid.test": false, "admin@kipitid.test": false} {
		b := app.browser(t)
		b.signIn(email)
		f := newFlow("verified")
		tokens, e := exchange(t, party, code(t, authorize(t, b, party, f), f), f)
		if e != "" {
			t.Fatal(e)
		}
		if got := tokens.IDTokenClaims.Claims["email_verified"]; got != verified {
			t.Errorf("%s: email_verified = %v", email, got)
		}
		var me struct{ EmailVerifiedAt *string }
		if b.do("GET", "/api/me", nil, &me); (me.EmailVerifiedAt != nil) != verified {
			t.Errorf("%s: emailVerifiedAt = %v", email, me.EmailVerifiedAt)
		}
	}
}
