package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// auditWhere is the first page of the audit log the query matches.
func auditWhere(t *testing.T, admin *client, query url.Values) []auditEvent {
	t.Helper()
	var evs []auditEvent
	want(t, "audit "+query.Encode(), admin.do("GET", "/api/admin/audit?"+query.Encode(), nil, &evs), http.StatusOK)
	return evs
}

// summary is each event's kind and email, newest first.
func summary(evs []auditEvent) string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Kind + " " + e.Email
	}
	return strings.Join(out, ", ")
}

// The admin looks into what happened to Bo: his events whatever the case of his email, the bans, the admin's actions,
// a few minutes of the log, a search; a filter the server can't use is refused, and a member still learns nothing.
func TestJourneyAuditFilters(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	id := bo.me().ID
	app.clock.advance(time.Minute)
	start := app.clock.now()
	for range 2 {
		want(t, "wrong", app.client(t).do("POST", "/api/auth/login", map[string]string{"email": "BO@kipitid.test", "password": "guess guess"}, nil),
			http.StatusUnauthorized)
	}
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+id+"/ban", map[string]string{"reason": "50% spam"}, nil), http.StatusNoContent)
	end := app.clock.now()
	app.clock.advance(time.Minute)
	want(t, "unban", admin.do("DELETE", "/api/admin/users/"+id+"/ban", nil, nil), http.StatusNoContent)

	for _, c := range []struct {
		query url.Values
		want  string
	}{
		{url.Values{"kind": {"banned,unbanned"}}, "unbanned bo@kipitid.test, banned bo@kipitid.test"},
		{url.Values{"email": {"Bo@Kipitid.test"}, "kind": {"sign_in_failed,invite_accepted"}},
			"sign_in_failed bo@kipitid.test, sign_in_failed bo@kipitid.test, invite_accepted bo@kipitid.test"},
		{url.Values{"actor": {"admin@kipitid.test"}}, "unbanned bo@kipitid.test, banned bo@kipitid.test, invite_created bo@kipitid.test"},
		{url.Values{"from": {start.Format(time.RFC3339Nano)}, "to": {end.Format(time.RFC3339Nano)}},
			"banned bo@kipitid.test, sign_in_failed bo@kipitid.test, sign_in_failed bo@kipitid.test"},
		{url.Values{"q": {"50%"}}, "banned bo@kipitid.test"},
		{url.Values{"ip": {"127.0.0.1"}, "kind": {"setup"}}, "setup admin@kipitid.test"},
		{url.Values{"ip": {"::1"}}, ""},
	} {
		if got := summary(auditWhere(t, admin, c.query)); got != c.want {
			t.Errorf("%s: %s, want %s", c.query.Encode(), got, c.want)
		}
	}
	// Pages of a filtered log go on from the last event of the page before.
	failed := url.Values{"kind": {"sign_in_failed"}}
	first := auditWhere(t, admin, failed)
	failed.Set("before", first[0].ID)
	if rest := auditWhere(t, admin, failed); summary(rest) != "sign_in_failed bo@kipitid.test" {
		t.Errorf("after %s: %s", first[0].ID, summary(rest))
	}

	want(t, "unknown kind", admin.do("GET", "/api/admin/audit?kind=nope", nil, nil), http.StatusBadRequest, "invalid_filter")
	want(t, "from after to", admin.do("GET", "/api/admin/audit?from="+url.QueryEscape(end.Format(time.RFC3339))+"&to="+
		url.QueryEscape(start.Add(-time.Hour).Format(time.RFC3339)), nil, nil), http.StatusBadRequest, "invalid_filter")
	cy := app.join(t, admin, "cy@kipitid.test", "Cy")
	want(t, "a member, bad filter", cy.do("GET", "/api/admin/audit?kind=nope", nil, nil), http.StatusForbidden, "admin_only")
}
