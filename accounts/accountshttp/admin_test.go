package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Each audit filter comes from its query parameter (the store applies it: the fake keeps kinds, email and actor, and
// what it was asked for); one the server can't use is a 400 the app can translate.
func TestAuditFilters(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	for _, c := range []struct {
		query string
		kinds string // the kinds answered, newest first
		check func(accounts.AuditFilter) bool
	}{
		{"", "totp_enabled setup", nil},
		{"kind=setup,banned", "setup", nil},
		{"email=ADMIN@B.C&actor=", "totp_enabled setup", nil},
		{"actor=admin@b.c", "", nil},
		{"ip=192.0.2.1", "totp_enabled setup", func(f accounts.AuditFilter) bool { return f.Net == "192.0.2.1" }},
		{"from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00%2B02:00", "totp_enabled setup",
			func(f accounts.AuditFilter) bool {
				return f.From.Year() == 2000 && f.To.Equal(time.Date(2099, 12, 31, 22, 0, 0, 0, time.UTC))
			}},
		{"q=" + url.QueryEscape("192.0.2"), "totp_enabled setup", func(f accounts.AuditFilter) bool { return f.Q == "192.0.2" }},
		{"before=zzzz", "totp_enabled setup", nil},
		{"before=0000", "", nil},
	} {
		w := a.do(req{method: "GET", path: "/api/admin/audit?" + c.query, cookie: admin})
		var evs []accounts.AuditEvent
		if err := json.Unmarshal(w.Body.Bytes(), &evs); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.query, w.Code, w.Body)
		}
		kinds := make([]string, len(evs))
		for i, e := range evs {
			kinds[i] = string(e.Kind)
		}
		if got := strings.Join(kinds, " "); got != c.kinds {
			t.Errorf("%s: %q, want %q", c.query, got, c.kinds)
		}
		if c.check != nil && !c.check(a.repo.Filter()) {
			t.Errorf("%s: filter %+v", c.query, a.repo.Filter())
		}
	}
	for _, query := range []string{
		"kind=nope",
		"kind=setup,",
		"email=" + strings.Repeat("a", 255),
		"ip=192.0.2",
		"from=2026-11-01",
		"to=tomorrow",
		"from=2026-11-02T00:00:00Z&to=2026-11-01T00:00:00Z",
		"q=" + strings.Repeat("a", 101),
	} {
		want(t, query, a.do(req{method: "GET", path: "/api/admin/audit?" + query, cookie: admin}), http.StatusBadRequest, "invalid_filter")
	}
}

// The admin's user management: the users, bans, groups and the links handed to someone who lost their way in.
func TestUserRoutes(t *testing.T) {
	a := newApp(t, config{mail: true})
	admin := a.setUp(t)
	a.enroll(t, admin)
	ana := invite(t, a, admin, "ana@b.c")
	id := a.user(t, ana).ID
	var us []user
	if w := a.do(req{method: "GET", path: "/api/admin/users", cookie: admin}); json.Unmarshal(w.Body.Bytes(), &us) != nil || len(us) != 2 {
		t.Fatalf("users: %s", w.Body)
	}
	want(t, "a member", a.do(req{method: "GET", path: "/api/admin/users", cookie: ana}), http.StatusForbidden, "admin_only")
	if w := a.do(req{method: "GET", path: "/api/admin/groups", cookie: admin}); strings.TrimSpace(w.Body.String()) != `["admin"]` {
		t.Errorf("groups: %s", w.Body)
	}
	if w := a.do(req{method: "PUT", path: "/api/admin/users/" + id + "/groups/admin", cookie: admin}); w.Code != http.StatusNoContent || !a.user(t, ana).IsAdmin() {
		t.Fatalf("make admin: %d %s", w.Code, w.Body)
	}
	if w := a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/groups/admin", cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("take admin: %d %s", w.Code, w.Body)
	}
	if w := a.do(req{method: "POST", path: "/api/admin/users/" + id + "/recovery-link", body: `{}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("recovery link: %d %s", w.Code, w.Body)
	}
	want(t, "ban without a reason", a.do(req{method: "PUT", path: "/api/admin/users/" + id + "/ban", body: `{"reason":""}`, cookie: admin}),
		http.StatusBadRequest, "reason_required")
	if w := a.do(req{method: "PUT", path: "/api/admin/users/" + id + "/ban", body: `{"reason":"spam"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("ban: %d %s", w.Code, w.Body)
	}
	want(t, "banned, signed out", a.do(req{method: "GET", path: "/api/me", cookie: ana}), http.StatusUnauthorized, "signed_out")
	want(t, "banned, sign in", a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`}),
		http.StatusForbidden, "banned")
	if w := a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/ban", cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("unban: %d %s", w.Code, w.Body)
	}
	if w := a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`}); w.Code != http.StatusOK {
		t.Errorf("unbanned: %d %s", w.Code, w.Body)
	}
}

// An admin lists a member's sessions and ends one or all of them, without a ban; the member signs in again.
func TestUserSessionRoutes(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	ana := invite(t, a, admin, "ana@b.c")
	id := a.user(t, ana).ID
	sessions := func() []accounts.SessionView {
		t.Helper()
		var list []accounts.SessionView
		w := a.do(req{method: "GET", path: "/api/admin/users/" + id + "/sessions", cookie: admin})
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
			t.Fatalf("sessions: %d %s", w.Code, w.Body)
		}
		return list
	}
	list := sessions()
	if len(list) != 1 || list[0].Current || list[0].IP == "" {
		t.Fatalf("sessions = %+v", list)
	}
	want(t, "own sessions", a.do(req{method: "GET", path: "/api/admin/users/" + a.user(t, admin).ID + "/sessions", cookie: admin}),
		http.StatusBadRequest, "self")
	want(t, "an unknown session", a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/sessions/nope", cookie: admin}),
		http.StatusNotFound, "not_found")
	if w := a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/sessions/" + list[0].ID, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("end one: %d %s", w.Code, w.Body)
	}
	want(t, "signed out", a.do(req{method: "GET", path: "/api/me", cookie: ana}), http.StatusUnauthorized, "signed_out")

	for range 2 {
		if w := a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`}); w.Code != http.StatusOK {
			t.Fatalf("signs in again: %d %s", w.Code, w.Body)
		}
	}
	if w := a.do(req{method: "DELETE", path: "/api/admin/users/" + id + "/sessions", cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("end all: %d %s", w.Code, w.Body)
	}
	if list := sessions(); len(list) != 0 {
		t.Errorf("after ending all = %+v", list)
	}
}

// An admin deletes an account, not their own.
func TestDeleteUserRoute(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	ana := invite(t, a, admin, "ana@b.c")
	id := a.user(t, ana).ID
	want(t, "self", a.do(req{method: "DELETE", path: "/api/admin/users/" + a.user(t, admin).ID, cookie: admin}), http.StatusBadRequest, "self")
	want(t, "unknown", a.do(req{method: "DELETE", path: "/api/admin/users/nope", cookie: admin}), http.StatusNotFound, "not_found")
	if w := a.do(req{method: "DELETE", path: "/api/admin/users/" + id, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	want(t, "deleted, signed out", a.do(req{method: "GET", path: "/api/me", cookie: ana}), http.StatusUnauthorized, "signed_out")
	want(t, "deleted, sign in", a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`}),
		http.StatusUnauthorized, "invalid_credentials")
}
