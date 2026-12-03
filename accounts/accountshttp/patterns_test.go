package accountshttp_test

import (
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

// remount serves a's service on a new mux, the app's own routes being what routes registers.
func (a *app) remount(o accountshttp.Options[user], routes func(mux *http.ServeMux)) {
	o.Cookie = "kipitfit"
	mux := http.NewServeMux()
	a.srv = accountshttp.Mount(mux, a.svc, o)
	routes(mux)
	a.h = a.srv.Protect(mux)
}

// root of a sub-mux, or /api/admin itself.
func TestAdminPatterns(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	member := invite(t, a, admin, "member@b.c")
	sub := http.NewServeMux()
	sub.HandleFunc("GET /api/admin/sub/report", a.mine)
	a.remount(accountshttp.Options[user]{}, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/admin/stats", a.mine)
		mux.HandleFunc("/api/admin/export", a.mine)
		mux.HandleFunc("example.com/api/admin/host", a.mine)
		mux.HandleFunc("GET example.com/api/admin/both", a.mine)
		mux.HandleFunc("GET /api/admin", a.mine)
		mux.Handle("/api/admin/sub/", sub)
		mux.HandleFunc("GET /api/administrators", a.mine)
	})
	for _, p := range []string{"/api/admin/stats", "/api/admin/export", "/api/admin/host", "/api/admin/both", "/api/admin",
		"/api/admin/sub/report", "/api/admin/sub/nope"} {
		want(t, "member on "+p, a.do(req{method: "GET", path: p, cookie: member}), http.StatusForbidden, "admin_only")
		want(t, "admin without a second factor on "+p, a.do(req{method: "GET", path: p, cookie: admin}), http.StatusForbidden,
			"mfa_setup_required")
	}
	if w := a.do(req{method: "GET", path: "/api/administrators", cookie: member}); w.Code != http.StatusOK {
		t.Errorf("a route only starting like it: %d %s", w.Code, w.Body)
	}
}

// Only the routes Mount serves are public: an app's own route on a pattern of a route left out needs a session.
func TestPublicOnlyWhenMounted(t *testing.T) {
	a := newApp(t, config{})
	a.remount(accountshttp.Options[user]{LocalOff: true}, func(mux *http.ServeMux) {
		mux.HandleFunc("POST /api/auth/login", a.mine)
		mux.HandleFunc("GET "+accountshttp.LinkPath, a.mine)
	})
	want(t, "login left out", a.do(req{method: "POST", path: "/api/auth/login", body: `{}`}), http.StatusUnauthorized, "signed_out")
	want(t, "link step left out", a.do(req{method: "GET", path: accountshttp.LinkPath}), http.StatusUnauthorized, "signed_out")
	if w := a.do(req{method: "GET", path: "/api/auth/state"}); w.Code != http.StatusOK {
		t.Errorf("state: %d %s", w.Code, w.Body)
	}
}
