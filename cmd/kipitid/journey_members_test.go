package main

import (
	"net/http"
	"testing"
)

// The admin sees where Bo is signed in, signs him out of one browser, then of all, without a ban: he signs in again.
// Then the admin deletes Cy, as Cy could have: signed out, gone from the members, and in the audit log.
func TestJourneyAdminEndsSessionsAndDeletes(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	laptop := app.client(t)
	want(t, "Bo on his laptop", laptop.do("POST", "/api/auth/login", map[string]string{"email": "bo@kipitid.test", "password": password}, nil), http.StatusOK)
	id := bo.me().ID
	sessions := func() []session {
		t.Helper()
		var list []session
		want(t, "Bo's sessions", admin.do("GET", "/api/admin/users/"+id+"/sessions", nil, &list), http.StatusOK)
		return list
	}
	if list := sessions(); len(list) != 2 {
		t.Fatalf("sessions = %+v", list)
	}
	want(t, "a member", bo.do("GET", "/api/admin/users/"+id+"/sessions", nil, nil), http.StatusForbidden, "admin_only")
	want(t, "end the laptop's", admin.do("DELETE", "/api/admin/users/"+id+"/sessions/"+laptop.sessionID(), nil, nil), http.StatusNoContent)
	want(t, "the laptop signed out", laptop.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
	if list := sessions(); len(list) != 1 || list[0].ID != bo.sessionID() {
		t.Fatalf("after ending one = %+v", list)
	}
	want(t, "end all", admin.do("DELETE", "/api/admin/users/"+id+"/sessions", nil, nil), http.StatusNoContent)
	want(t, "Bo signed out", bo.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
	want(t, "Bo signs in again", bo.do("POST", "/api/auth/login", map[string]string{"email": "bo@kipitid.test", "password": password}, nil), http.StatusOK)

	cy := app.join(t, admin, "cy@kipitid.test", "Cy")
	want(t, "own account", admin.do("DELETE", "/api/admin/users/"+admin.me().ID, nil, nil), http.StatusBadRequest, "self")
	want(t, "delete Cy", admin.do("DELETE", "/api/admin/users/"+cy.me().ID, nil, nil), http.StatusNoContent)
	want(t, "Cy signed out", cy.do("GET", "/api/me", nil, nil), http.StatusUnauthorized)
	var us []user
	want(t, "members", admin.do("GET", "/api/admin/users", nil, &us), http.StatusOK)
	for _, u := range us {
		if u.Email == "cy@kipitid.test" {
			t.Error("Cy is still a member")
		}
	}
	evs := audit(t, admin)
	for _, e := range []auditEvent{{Kind: "session_revoked", Email: "bo@kipitid.test"}, {Kind: "sessions_revoked", Email: "bo@kipitid.test"},
		{Kind: "account_deleted", Email: "cy@kipitid.test"}} {
		if !hasBy(evs, e.Kind, e.Email, "admin@kipitid.test") {
			t.Errorf("no %s of %s by the admin: %+v", e.Kind, e.Email, evs)
		}
	}
}

func hasBy(evs []auditEvent, kind, email, actor string) bool {
	for _, e := range evs {
		if e.Kind == kind && e.Email == email && e.Actor == actor {
			return true
		}
	}
	return false
}
