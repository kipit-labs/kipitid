package accountshttp_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// passApp takes "good" for a pass of Ana's.
func passApp(t *testing.T, h accountshttp.Options[user]) *app {
	home := accounts.Provider{Name: "kipitid", Issuer: "https://kipitid.test"}
	h.Home, h.UpdateMe, h.Agents = &holder{}, updateMe, tool
	return newApp(t, config{opts: accounts.Options[user]{Home: &home}, http: h, person: "sub-ana"})
}

func readPass(_ context.Context, token string) (accounts.Identity, error) {
	switch token {
	case "good":
		return accounts.Identity{Subject: "sub-ana", Email: "ana@b.c", Name: "Ana"}, nil
	case "down":
		return accounts.Identity{}, accounts.ErrProviderUnavailable
	}
	return accounts.Identity{}, accounts.ErrSignedOut
}

// A pass is its person on the app's own routes, but never signs in, manages the account or is an admin.
func TestPass(t *testing.T) {
	a := passApp(t, accountshttp.Options[user]{Pass: readPass, NoPass: []string{"GET /api/secret"}})
	admin := a.setUp(t)
	w := a.do(req{method: "GET", path: "/api/workouts", header: bearer("good")})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"email":"ana@b.c"`) || !strings.Contains(w.Body.String(), `"session":false`) {
		t.Fatalf("an app's route: %d %s", w.Code, w.Body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("a pass set a cookie")
	}
	want(t, "a bad one", a.do(req{method: "GET", path: "/api/workouts", header: bearer("bad")}), http.StatusUnauthorized, "signed_out")
	want(t, "the provider down", a.do(req{method: "GET", path: "/api/workouts", header: bearer("down")}), http.StatusBadRequest, "provider_unavailable")
	want(t, "no bearer", a.do(req{method: "GET", path: "/api/workouts", header: map[string]string{"Authorization": "Basic good"}}), http.StatusUnauthorized, "signed_out")
	w = a.do(req{method: "GET", path: "/api/workouts", header: bearer("good"), cookie: admin})
	if !strings.Contains(w.Body.String(), "admin@b.c") {
		t.Errorf("beside a session, whose the request stays: %s", w.Body)
	}
	cross := bearer("good")
	cross["Origin"] = "https://evil.example"
	want(t, "from another site", a.do(req{method: "PATCH", path: "/api/me", body: `{"unit":"lb"}`, header: cross}), http.StatusForbidden, "cross_origin")

	for _, route := range (accountshttp.Options[user]{Home: &holder{}, UpdateMe: updateMe, Agents: tool}).Routes() {
		method, pattern, ok := strings.Cut(route, " ")
		if !ok || accountshttp.Public(route) {
			continue
		}
		takes := route == "GET /api/me" || route == "PATCH /api/me"
		if a.srv.TakesPass(route) != takes {
			t.Errorf("%s takes a pass: %v", route, !takes)
		}
		r := a.do(req{method: method, path: path(pattern), body: "{}", header: bearer("good")})
		if refused := r.Code == http.StatusForbidden && code(r) == "no_pass"; refused == takes {
			t.Errorf("%s: %d %s", route, r.Code, r.Body)
		}
	}
	want(t, "the app's own admin route", a.do(req{method: "GET", path: "/api/admin/stats", header: bearer("good")}), http.StatusForbidden, "no_pass")
	for route, takes := range map[string]bool{"GET /api/workouts": true, "GET /api/secret": false, "GET /api/health": false,
		"GET /api/admin/stats": false, "": false} {
		if a.srv.TakesPass(route) != takes {
			t.Errorf("%q takes a pass: %v", route, !takes)
		}
	}
	if passApp(t, accountshttp.Options[user]{Pass: readPass, NoPass: []string{"PATCH /api/me"}}).srv.TakesPass("PATCH /api/me") {
		t.Error("an app can't keep its own settings from passes")
	}
}

// An app that doesn't ask for passes takes none.
func TestPassOff(t *testing.T) {
	a := passApp(t, accountshttp.Options[user]{})
	a.setUp(t)
	want(t, "off", a.do(req{method: "GET", path: "/api/workouts", header: bearer("good")}), http.StatusUnauthorized, "signed_out")
	if a.srv.TakesPass("GET /api/workouts") {
		t.Error("off, a route takes passes")
	}
}
