package main

import (
	"net/http"
	"strings"
	"testing"
)

type session struct {
	ID, UserAgent, IP string
	Current           bool
}

// Ana signs in on her phone and laptop, sees both, signs the phone out from the laptop, then changes her password,
// which signs out everything but the laptop.
func TestJourneySessionsAndPassword(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	laptop := app.join(t, admin, "ana@kipitid.test", "Ana")
	phone := app.client(t)
	phone.ua = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1"
	want(t, "phone sign-in", phone.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": password}, nil), http.StatusOK)

	var list []session
	want(t, "sessions", laptop.do("GET", "/api/me/sessions", nil, &list), http.StatusOK)
	if len(list) != 2 || !list[1].Current || !strings.Contains(list[0].UserAgent, "iPhone") || list[0].IP != "127.0.0.1" {
		t.Fatalf("sessions = %+v", list)
	}
	want(t, "revoke this one", laptop.do("DELETE", "/api/me/sessions/"+list[1].ID, nil, nil), http.StatusBadRequest, "current_session")
	want(t, "revoke the phone", laptop.do("DELETE", "/api/me/sessions/"+list[0].ID, nil, nil), http.StatusNoContent)
	want(t, "phone signed out", phone.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "someone else's session", admin.do("DELETE", "/api/me/sessions/"+list[1].ID, nil, nil), http.StatusNotFound, "not_found")

	want(t, "phone again", phone.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": password}, nil), http.StatusOK)
	want(t, "wrong current password", laptop.do("PUT", "/api/me/password", map[string]string{"currentPassword": "nope", "password": "a new password"}, nil),
		http.StatusBadRequest, "wrong_password")
	want(t, "short new password", laptop.do("PUT", "/api/me/password", map[string]string{"currentPassword": password, "password": "short"}, nil),
		http.StatusBadRequest, "password_too_short")
	want(t, "change", laptop.do("PUT", "/api/me/password", map[string]string{"currentPassword": password, "password": "a new password"}, nil), http.StatusNoContent)
	want(t, "laptop stays", laptop.do("GET", "/api/me", nil, nil), http.StatusOK)
	want(t, "phone signed out", phone.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	want(t, "old password", phone.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": password}, nil),
		http.StatusUnauthorized, "invalid_credentials")
	want(t, "new password", phone.do("POST", "/api/auth/login", map[string]string{"email": "ana@kipitid.test", "password": "a new password"}, nil), http.StatusOK)
	want(t, "sign out everywhere else", phone.do("DELETE", "/api/me/sessions", nil, nil), http.StatusNoContent)
	want(t, "laptop out", laptop.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
}

// Without email, Ana who forgot her password asks the admin, who copies her a link; it works once and signs out
// her old sessions.
func TestJourneyResetWithoutEmail(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	old := app.join(t, admin, "ana@kipitid.test", "Ana")
	ana := app.client(t)
	want(t, "forgot", ana.do("POST", "/api/auth/password/forgot", map[string]string{"email": "ana@kipitid.test"}, nil), http.StatusBadRequest, "email_disabled")

	id := old.me().ID
	want(t, "member asks for a link", old.do("POST", "/api/admin/users/"+id+"/password-link", map[string]bool{}, nil), http.StatusForbidden, "admin_only")
	var link struct {
		Link      string
		EmailSent bool
	}
	want(t, "link", admin.do("POST", "/api/admin/users/"+id+"/password-link", map[string]bool{}, &link), http.StatusOK)
	if link.EmailSent || !strings.Contains(link.Link, "/reset-password#token=") {
		t.Fatalf("link = %+v", link)
	}
	token := tokenIn(t, link.Link)
	want(t, "short", ana.do("POST", "/api/auth/password/reset", map[string]string{"token": token, "password": "short"}, nil), http.StatusBadRequest, "password_too_short")
	want(t, "reset", ana.do("POST", "/api/auth/password/reset", map[string]string{"token": token, "password": "a new password"}, nil), http.StatusOK)
	if me := ana.me(); me.Email != "ana@kipitid.test" {
		t.Errorf("signed in as %+v", me)
	}
	want(t, "old session", old.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
	want(t, "twice", app.client(t).do("POST", "/api/auth/password/reset", map[string]string{"token": token, "password": "another password"}, nil),
		http.StatusBadRequest, "invalid_reset")
}

// With email, the reset link comes by email: in the account's language, once a minute at most, and nothing tells
// an unknown address apart.
func TestJourneyResetByEmail(t *testing.T) {
	app := newTestApp(t, withMail)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	want(t, "French", ana.do("PATCH", "/api/me", map[string]string{"language": "fr"}, nil), http.StatusOK)
	var state struct{ EmailEnabled bool }
	app.client(t).do("GET", "/api/auth/state", nil, &state)
	if !state.EmailEnabled {
		t.Error("email off")
	}

	anon := app.client(t)
	want(t, "unknown", anon.do("POST", "/api/auth/password/forgot", map[string]string{"email": "nobody@kipitid.test"}, nil), http.StatusNoContent)
	want(t, "forgot", anon.do("POST", "/api/auth/password/forgot", map[string]string{"email": "Ana@kipitid.test"}, nil), http.StatusNoContent)
	app.wait() // sent in the background
	if len(app.mail.sent) != 1 || app.mail.sent[0].subject != "Réinitialisez votre mot de passe" {
		t.Fatalf("sent = %+v", app.mail.sent)
	}
	want(t, "again", anon.do("POST", "/api/auth/password/forgot", map[string]string{"email": "ana@kipitid.test"}, nil), http.StatusNoContent)
	if app.wait(); len(app.mail.sent) != 1 {
		t.Errorf("sent twice within a minute")
	}
	token := tokenIn(t, app.lastLink(t, "ana@kipitid.test"))
	want(t, "reset", anon.do("POST", "/api/auth/password/reset", map[string]string{"token": token, "password": "a new password"}, nil), http.StatusOK)
	want(t, "signed in", anon.do("GET", "/api/me", nil, nil), http.StatusOK)

	// An invite goes by email when asked.
	var inv struct{ EmailSent bool }
	want(t, "invite", admin.do("POST", "/api/admin/invites", map[string]any{"email": "bo@kipitid.test", "send": true}, &inv), http.StatusCreated)
	if !inv.EmailSent || !strings.Contains(app.lastLink(t, "bo@kipitid.test"), "/invite#token=") {
		t.Errorf("invite = %+v", inv)
	}

	// An admin's password link goes to the person alone: the admin never sees it, so can't use it.
	var link map[string]any
	id := anon.me().ID
	want(t, "password link", admin.do("POST", "/api/admin/users/"+id+"/password-link", map[string]bool{}, &link), http.StatusOK)
	if _, shown := link["link"]; shown || link["emailSent"] != true {
		t.Errorf("link = %+v", link)
	}
	token = tokenIn(t, app.lastLink(t, "ana@kipitid.test"))
	want(t, "reset by the emailed link", app.client(t).do("POST", "/api/auth/password/reset", map[string]string{"token": token, "password": "a third password"}, nil), http.StatusOK)
}
