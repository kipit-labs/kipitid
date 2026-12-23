package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
)

type auditEvent struct{ ID, Kind, Email, Actor, IP, Detail string }

func audit(t *testing.T, admin *client) []auditEvent {
	t.Helper()
	var evs []auditEvent
	want(t, "audit", admin.do("GET", "/api/admin/audit", nil, &evs), http.StatusOK)
	return evs
}

// has reports whether evs hold one of kind about email.
func has(evs []auditEvent, kind, email string) bool {
	for _, e := range evs {
		if e.Kind == kind && e.Email == email {
			return true
		}
	}
	return false
}

// The admin bans Bo: he is signed out, sees why when he signs in, and gets back in once unbanned. Each step is in
// the audit log.
func TestJourneyBan(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	id := bo.me().ID
	want(t, "member bans", bo.do("PUT", "/api/admin/users/"+id+"/ban", map[string]string{"reason": "x"}, nil), http.StatusForbidden, "admin_only")
	want(t, "no reason", admin.do("PUT", "/api/admin/users/"+id+"/ban", map[string]string{"reason": ""}, nil), http.StatusBadRequest, "reason_required")
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+id+"/ban", map[string]string{"reason": "Spam"}, nil), http.StatusNoContent)
	want(t, "signed out", bo.do("GET", "/api/me", nil, nil), http.StatusUnauthorized, "signed_out")
	r := bo.do("POST", "/api/auth/login", map[string]string{"email": "bo@kipitid.test", "password": password}, nil)
	want(t, "banned sign-in", r, http.StatusForbidden, "banned")
	var e struct{ Params struct{ Reason string } }
	_ = json.Unmarshal(r.body, &e)
	if e.Params.Reason != "Spam" {
		t.Errorf("reason = %s", r)
	}
	var users []user
	admin.do("GET", "/api/admin/users", nil, &users)
	if len(users) != 2 || users[1].Name != "Bo" || users[1].BannedAt == nil || users[1].BanReason != "Spam" {
		t.Fatalf("users = %+v", users)
	}
	want(t, "no link while banned", admin.do("POST", "/api/admin/users/"+id+"/password-link", map[string]bool{}, nil), http.StatusConflict, "banned_user")
	want(t, "unban", admin.do("DELETE", "/api/admin/users/"+id+"/ban", nil, nil), http.StatusNoContent)
	want(t, "back in", bo.do("POST", "/api/auth/login", map[string]string{"email": "bo@kipitid.test", "password": password}, nil), http.StatusOK)
	admin.do("GET", "/api/admin/users", nil, &users)
	// The admin's is the setup, Bo's the sign-in just now.
	if users[0].LastSignInAt == nil || users[1].LastSignInAt == nil {
		t.Errorf("last sign-ins: %+v", users)
	}

	evs := audit(t, admin)
	if !has(evs, "setup", "admin@kipitid.test") || !has(evs, "banned", "bo@kipitid.test") || !has(evs, "sign_in", "bo@kipitid.test") {
		t.Errorf("audit = %+v", evs)
	}
	if evs[1].Kind != "unbanned" || evs[1].Actor != "admin@kipitid.test" || evs[2].Detail != "Spam" {
		t.Errorf("audit = %+v", evs)
	}
	want(t, "member reads the log", bo.do("GET", "/api/admin/audit", nil, nil), http.StatusForbidden, "admin_only")
}

// The admin makes Bo admin: once he set up a second factor, he invites people himself; admins can't change their own
// groups, so one remains.
// Wrong passwords show in the log, and five lock the account from that network; the refusal shows too.
func TestJourneyAdminsAndLockout(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	id := bo.me().ID
	want(t, "Bo can't invite yet", bo.do("POST", "/api/admin/invites", map[string]string{"email": "cy@kipitid.test"}, nil), http.StatusForbidden, "admin_only")
	want(t, "unknown group", admin.do("PUT", "/api/admin/users/"+id+"/groups/kipitrek:admin", nil, nil), http.StatusBadRequest, "unknown_group")
	want(t, "make Bo admin", admin.do("PUT", "/api/admin/users/"+id+"/groups/admin", nil, nil), http.StatusNoContent)
	if me := bo.me(); len(me.Groups) != 1 || me.Groups[0] != "admin" {
		t.Fatalf("Bo = %+v", me)
	}
	// Admins need a second factor: Bo is sent to set one up before anything else.
	want(t, "Bo without a second factor", bo.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "mfa_setup_required")
	app.enroll(t, bo)
	app.join(t, bo, "cy@kipitid.test", "Cy")
	want(t, "an admin's password link", bo.do("POST", "/api/admin/users/"+admin.me().ID+"/password-link", map[string]bool{}, nil),
		http.StatusConflict, "admin_user")
	want(t, "ban an admin", bo.do("PUT", "/api/admin/users/"+admin.me().ID+"/ban", map[string]string{"reason": "x"}, nil), http.StatusConflict, "admin_user")
	want(t, "own groups", bo.do("DELETE", "/api/admin/users/"+id+"/groups/admin", nil, nil), http.StatusBadRequest, "self")
	want(t, "remove Bo", admin.do("DELETE", "/api/admin/users/"+id+"/groups/admin", nil, nil), http.StatusNoContent)
	want(t, "Bo no longer admin", bo.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "admin_only")

	eve := app.client(t)
	for range 5 {
		want(t, "wrong", eve.do("POST", "/api/auth/login", map[string]string{"email": "cy@kipitid.test", "password": "guess guess"}, nil), http.StatusUnauthorized)
	}
	want(t, "locked", app.client(t).do("POST", "/api/auth/login", map[string]string{"email": "cy@kipitid.test", "password": password}, nil),
		http.StatusTooManyRequests, "account_locked")
	evs := audit(t, admin)
	if !has(evs, "group_added", "bo@kipitid.test") || !has(evs, "group_removed", "bo@kipitid.test") || evs[0].Kind != "locked" ||
		evs[1].Kind != "sign_in_failed" || evs[1].IP != "127.0.0.1" {
		t.Errorf("audit = %+v", evs)
	}
}

// With KIPITID_ADMIN_MFA=false the first admin goes on without a second factor; once they add one it is asked for.
func TestJourneyAdminMFAOptional(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { c.AdminMFAOptional = true })
	admin := app.client(t)
	want(t, "setup", admin.do("POST", "/api/auth/setup", map[string]string{"setupToken": setupToken, "email": "admin@kipitid.test", "name": "Admin",
		"username": "admin1", "password": password}, nil), http.StatusCreated)
	want(t, "admin without a second factor", admin.do("GET", "/api/admin/users", nil, nil), http.StatusOK)
	app.enroll(t, admin)
	app.clock.advance(time.Hour)
	want(t, "with one, past the window", admin.do("GET", "/api/admin/users", nil, nil), http.StatusForbidden, "step_up_required")
}

// Bo deletes his account: he is signed out, can't sign back in, and his email can be invited again. The only admin
// can't leave the others without one.
func TestJourneyDeleteAccount(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	want(t, "wrong password", bo.do("DELETE", "/api/me", map[string]string{"password": "not my password"}, nil), http.StatusBadRequest, "wrong_password")
	want(t, "delete", bo.do("DELETE", "/api/me", map[string]string{"password": password}, nil), http.StatusNoContent)
	want(t, "signed out", bo.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
	want(t, "can't sign back in", bo.do("POST", "/api/auth/login", map[string]string{"email": "bo@kipitid.test", "password": password}, nil),
		http.StatusUnauthorized, "invalid_credentials")
	if !has(audit(t, admin), "account_deleted", "bo@kipitid.test") {
		t.Error("deletion not audited")
	}
	cy := app.join(t, admin, "bo@kipitid.test", "Bo again")
	want(t, "the only admin", admin.do("DELETE", "/api/me", map[string]string{"password": password}, nil), http.StatusConflict, "last_admin")
	want(t, "make Bo admin", admin.do("PUT", "/api/admin/users/"+cy.me().ID+"/groups/admin", nil, nil), http.StatusNoContent)
	want(t, "then the admin can go", admin.do("DELETE", "/api/me", map[string]string{"password": password}, nil), http.StatusNoContent)
}
