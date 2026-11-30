package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// On a server sending email, signing up mails a link and the account exists once it is opened, its email verified,
// signed in. An address with an account gets the same answer, and an email saying so instead of a link.
func TestJourneySignUpVerifiesEmail(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withMail(c); c.RegistrationEnabled = true })
	admin := app.setUp(t)
	body := map[string]string{"email": "zoe@kipitid.test", "name": "Zoé", "username": "zoe", "password": password}
	zoe := app.client(t)
	var answer struct{ Verify bool }
	want(t, "sign up", zoe.do("POST", "/api/auth/register", body, &answer), http.StatusAccepted)
	if !answer.Verify {
		t.Fatalf("answer %+v", answer)
	}
	want(t, "not signed in yet", zoe.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	link := app.lastLink(t, "zoe@kipitid.test")
	if !strings.Contains(link, "/verify-email#token=") {
		t.Fatalf("link %q", link)
	}
	opener := app.client(t) // the link may open in another browser
	verify := map[string]string{"token": tokenIn(t, link)}
	want(t, "open the link", opener.do("POST", "/api/auth/register/verify", verify, nil), http.StatusCreated)
	var me struct{ Email, EmailVerifiedAt string }
	if opener.do("GET", "/api/me", nil, &me); me.Email != "zoe@kipitid.test" || me.EmailVerifiedAt == "" {
		t.Errorf("me = %+v", me)
	}
	want(t, "the link twice", app.client(t).do("POST", "/api/auth/register/verify", verify, nil), http.StatusBadRequest, "invalid_signup")

	want(t, "sign up again", app.client(t).do("POST", "/api/auth/register", body, &answer), http.StatusAccepted)
	if link := app.lastLink(t, "zoe@kipitid.test"); !strings.HasSuffix(link, "/forgot-password") {
		t.Errorf("an address with an account got %q", link)
	}
	if !has(audit(t, admin), "registered", "zoe@kipitid.test") {
		t.Error("no registered event")
	}
}
