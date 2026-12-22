package main

import (
	"net/http"
	"testing"
)

// A person moves to another address: the link mailed there makes the change, from any browser signed in to the
// account; the old address is told, and only the new one signs in.
func TestJourneyChangeEmail(t *testing.T) {
	app := newTestApp(t, withMail)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	body := map[string]string{"email": "Ana.New@kipitid.test", "password": password}
	want(t, "ask", ana.do("PUT", "/api/me/email", body, nil), http.StatusAccepted)
	link := map[string]string{"token": tokenIn(t, app.lastLink(t, "ana.new@kipitid.test"))}
	want(t, "signed out", app.client(t).do("POST", "/api/me/email/confirm", link, nil), http.StatusUnauthorized, "signed_out")
	want(t, "another account", admin.do("POST", "/api/me/email/confirm", link, nil), http.StatusBadRequest, "invalid_email_change")
	var me struct{ Email, EmailVerifiedAt string }
	want(t, "confirm", ana.do("POST", "/api/me/email/confirm", link, &me), http.StatusOK)
	if me.Email != "ana.new@kipitid.test" || me.EmailVerifiedAt == "" {
		t.Errorf("me = %+v", me)
	}
	app.wait()
	if last := app.mail.sent[len(app.mail.sent)-1]; last.to != "ana@kipitid.test" {
		t.Errorf("the notice went to %q", last.to)
	}
	if !has(audit(t, admin), "email_changed", "ana.new@kipitid.test") {
		t.Error("no email_changed in the audit log")
	}
	login := func(email string) response {
		return app.client(t).do("POST", "/api/auth/login", map[string]string{"email": email, "password": password}, nil)
	}
	want(t, "the old address", login("ana@kipitid.test"), http.StatusUnauthorized, "invalid_credentials")
	want(t, "the new one", login("ana.new@kipitid.test"), http.StatusOK)
	want(t, "taken", admin.do("PUT", "/api/me/email", map[string]string{"email": "ana.new@kipitid.test", "password": password}, nil), http.StatusConflict, "email_taken")
}
