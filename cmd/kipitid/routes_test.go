package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
)

type access int

const (
	public access = iota
	member        // any signed-in user
	admin
	appOnly // a kipit app, with its client credentials; a session is no use
)

// routeAccess is every API and OpenID Connect route and who may call it. The OpenID Connect ones are public to
// the session check: an app's secret, a bearer token or the sign-in itself is their credential.
var routeAccess = map[string]access{
	"GET /api/health":                               public,
	"GET /api/auth/state":                           public,
	"GET /api/branding/logo":                        public,
	"GET /api/pictures/{token}":                     public,
	"GET /api/me/picture":                           member,
	"PUT /api/me/picture":                           member,
	"DELETE /api/me/picture":                        member,
	"POST /api/provision/clients":                   public,
	"GET /api/provision/clients/{id}":               public,
	"DELETE /api/provision/clients/{id}":            public,
	"PUT /api/provision/clients/{id}/access":        public,
	"GET /api/provision/groups":                     public,
	"POST /api/auth/setup":                          public,
	"POST /api/auth/login":                          public,
	"POST /api/auth/register":                       public,
	"POST /api/auth/register/verify":                public,
	"POST /api/auth/logout":                         public,
	"POST /api/auth/password/forgot":                public,
	"POST /api/auth/password/reset":                 public,
	"POST /api/auth/recover/options":                public,
	"POST /api/auth/recover":                        public,
	"POST /api/invites/preview":                     public,
	"POST /api/invites/accept":                      public,
	"POST /api/auth/mfa":                            public,
	"POST /api/auth/mfa/options":                    public,
	"POST /api/auth/passkey":                        public,
	"POST /api/auth/passkey/options":                public,
	"POST /api/auth/new-account/options":            public,
	"POST /api/auth/external/{id}/start":            public,
	"POST /api/auth/external/{id}/invite":           public,
	"GET /api/auth/external/callback":               public,
	"GET /api/me":                                   member,
	"PATCH /api/me":                                 member,
	"DELETE /api/me":                                member,
	"PUT /api/me/password":                          member,
	"PUT /api/me/username":                          member,
	"PUT /api/me/email":                             member,
	"POST /api/me/email/confirm":                    member,
	"GET /api/me/sessions":                          member,
	"DELETE /api/me/sessions":                       member,
	"DELETE /api/me/sessions/{id}":                  member,
	"GET /api/me/apps":                              member,
	"DELETE /api/me/apps/{id}":                      member,
	"GET /api/me/back/{id}":                         member,
	"GET /api/me/open-apps":                         member,
	"GET /api/me/open-apps/{id}/logo":               member,
	"GET /api/me/mfa":                               member,
	"POST /api/me/mfa":                              member,
	"POST /api/me/mfa/options":                      member,
	"POST /api/me/totp":                             member,
	"PUT /api/me/totp":                              member,
	"DELETE /api/me/totp":                           member,
	"POST /api/me/passkeys/options":                 member,
	"POST /api/me/passkeys":                         member,
	"PATCH /api/me/passkeys/{id}":                   member,
	"DELETE /api/me/passkeys/{id}":                  member,
	"POST /api/me/confirm":                          member,
	"GET /api/me/identities":                        member,
	"POST /api/me/identities":                       member,
	"DELETE /api/me/identities/{id}":                member,
	"GET /api/admin/users":                          admin,
	"DELETE /api/admin/users/{id}":                  admin,
	"GET /api/admin/users/{id}/sessions":            admin,
	"DELETE /api/admin/users/{id}/sessions":         admin,
	"DELETE /api/admin/users/{id}/sessions/{sid}":   admin,
	"GET /api/admin/users/{id}/picture":             admin,
	"DELETE /api/admin/users/{id}/picture":          admin,
	"POST /api/admin/users/{id}/recovery-link":      admin,
	"POST /api/admin/users/{id}/password-link":      admin,
	"PUT /api/admin/users/{id}/ban":                 admin,
	"DELETE /api/admin/users/{id}/ban":              admin,
	"GET /api/admin/groups":                         admin,
	"PUT /api/admin/branding":                       admin,
	"PUT /api/admin/branding/logo":                  admin,
	"DELETE /api/admin/branding/logo":               admin,
	"GET /api/admin/clients":                        admin,
	"GET /api/admin/shared-groups":                  admin,
	"POST /api/admin/shared-groups":                 admin,
	"DELETE /api/admin/shared-groups/{name}":        admin,
	"POST /api/admin/clients":                       admin,
	"PUT /api/admin/clients/{id}":                   admin,
	"DELETE /api/admin/clients/{id}":                admin,
	"PUT /api/admin/clients/{id}/theme":             admin,
	"PUT /api/admin/clients/{id}/calls/{app}":       admin,
	"PUT /api/admin/clients/{id}/logo":              admin,
	"DELETE /api/admin/clients/{id}/logo":           admin,
	"POST /api/admin/clients/{id}/secret":           admin,
	"DELETE /api/admin/clients/{id}/old-secret":     admin,
	"PUT /api/admin/users/{id}/groups/{group}":      admin,
	"DELETE /api/admin/users/{id}/groups/{group}":   admin,
	"GET /api/admin/invites":                        admin,
	"POST /api/admin/invites":                       admin,
	"DELETE /api/admin/invites/{id}":                admin,
	"GET /api/admin/audit":                          admin,
	"GET /api/admin/providers":                      admin,
	"POST /api/admin/providers":                     admin,
	"DELETE /api/admin/providers/{id}":              admin,
	"PUT /api/admin/providers/{id}/sign-in-off":     admin,
	"DELETE /api/admin/providers/{id}/sign-in-off":  admin,
	"GET /.well-known/openid-configuration":         public,
	"GET /oidc/authorize":                           public,
	"POST /oidc/authorize":                          public,
	"GET /oidc/login":                               public,
	"GET /oidc/consent":                             public,
	"POST /oidc/consent":                            public,
	"POST /oidc/token":                              public,
	"POST /oidc/revoke":                             public,
	"GET /oidc/userinfo":                            public,
	"POST /oidc/userinfo":                           public,
	"GET /oidc/end_session":                         public,
	"POST /oidc/end_session":                        public,
	"GET /oidc/keys":                                public,
	"GET /api/v1/changes":                           appOnly,
	"GET /api/v1/snapshot":                          appOnly,
	"GET /api/v1/theme":                             appOnly,
	"GET /api/v1/apps":                              appOnly,
	"POST /api/v1/passes":                           appOnly,
	"PUT /api/v1/blocks":                            appOnly,
	"DELETE /api/v1/blocks":                         appOnly,
	"GET /api/v1/users/{subject}/picture/{version}": appOnly,
	"POST /api/v1/friendships":                      appOnly,
	"POST /api/v1/friendships/accept":               appOnly,
	"DELETE /api/v1/friendships":                    appOnly,
	"POST /api/v1/import/friendships":               appOnly,
	"POST /api/v1/spaces":                           appOnly,
	"PATCH /api/v1/spaces/{id}":                     appOnly,
	"DELETE /api/v1/spaces/{id}":                    appOnly,
	"PUT /api/v1/spaces/{id}/members":               appOnly,
	"DELETE /api/v1/spaces/{id}/members":            appOnly,
}

func path(pattern string) string {
	return strings.NewReplacer("{id}", "01JDZ0000000000000000000ZZ", "{sid}", "01JDZ0000000000000000000ZY", "{group}", "admin", "{subject}", "01JDZ0000000000000000000ZZ").Replace(pattern)
}

// Signed out, only public routes answer; members are refused admin routes.
func TestRoutesRefuseWhoMayNotCallThem(t *testing.T) {
	app := newTestApp(t, withClients)
	adm := app.setUp(t)
	mem := app.join(t, adm, "member@kipitid.test", "Member")
	anon := app.client(t)
	for route, who := range routeAccess {
		method, pattern, _ := strings.Cut(route, " ")
		switch {
		case route == "POST /api/auth/logout", route == "DELETE /api/me/sessions":
			continue // would end the sessions the other checks use
		case who == appOnly:
			continue // TestAppRoutesNeedTheirSecret, away from this test's failed attempts
		}
		t.Run(route, func(t *testing.T) {
			r := anon.do(method, path(pattern), "{}", nil)
			signedOut := r.status == http.StatusUnauthorized && r.code() == "signed_out"
			if signedOut != (who != public) {
				t.Errorf("signed out: %d %s", r.status, r)
			}
			r = mem.do(method, path(pattern), "{}", nil)
			if refused := r.status == http.StatusForbidden && r.code() == "admin_only"; refused != (who == admin) {
				t.Errorf("member: %d %s", r.status, r)
			}
			if who != public && r.status == http.StatusUnauthorized {
				t.Errorf("member signed out: %s", r)
			}
		})
	}
}

// The apps' routes answer only a kipit app's client credentials: a session, even an admin's, is no use, and an oidc
// client's secret is refused.
func TestAppRoutesNeedTheirSecret(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withGrafana(c) })
	adm := app.setUp(t)
	mem := app.join(t, adm, "member@kipitid.test", "Member")
	for route, who := range routeAccess {
		if who != appOnly {
			continue
		}
		method, pattern, _ := strings.Cut(route, " ")
		t.Run(route, func(t *testing.T) {
			for _, c := range []*client{app.client(t), mem, adm} {
				want(t, "without the app's secret", c.do(method, path(pattern), "{}", nil), http.StatusUnauthorized, "invalid_client")
			}
			want(t, "an app that isn't a kipit app", app.grafana(t).do(method, path(pattern), "{}", nil), http.StatusForbidden, "first_party_only")
			if r := app.trek(t).do(method, path(pattern)+"?after=0", "{}", nil); r.status == http.StatusUnauthorized {
				t.Errorf("the app: %d %s", r.status, r)
			}
		})
	}
}

// Every admin route needs a second factor set up, then passed within minutes: an admin's stolen session alone does
// nothing there.
func TestAdminRoutesNeedMFA(t *testing.T) {
	app := newTestApp(t, nil)
	adm := app.setUp(t)
	bo := app.join(t, adm, "bo@kipitid.test", "Bo")
	want(t, "make Bo admin", adm.do("PUT", "/api/admin/users/"+bo.me().ID+"/groups/admin", nil, nil), http.StatusNoContent)
	app.clock.advance(15 * time.Minute)
	for route, who := range routeAccess {
		if who != admin {
			continue
		}
		method, pattern, _ := strings.Cut(route, " ")
		t.Run(route, func(t *testing.T) {
			want(t, "no second factor", bo.do(method, path(pattern), "{}", nil), http.StatusForbidden, "mfa_setup_required")
			want(t, "passed 15 minutes ago", adm.do(method, path(pattern), "{}", nil), http.StatusForbidden, "step_up_required")
		})
	}
}

// The API has no route routeAccess misses: an unknown one answers not_found, never a handler.
func TestRouteAccessIsComplete(t *testing.T) {
	app := newTestApp(t, withClients)
	adm := app.setUp(t)
	for _, route := range []string{"GET /api/admin/users/{id}", "POST /api/me", "GET /api/auth/password/reset",
		// op serves these too; kipitid doesn't route them.
		"GET /oidc/authorize/callback", "POST /oidc/introspect", "POST /oidc/login", "GET /oidc/token"} {
		method, pattern, _ := strings.Cut(route, " ")
		if _, listed := routeAccess[route]; listed {
			t.Fatalf("%s is listed", route)
		}
		if r := adm.do(method, path(pattern), nil, nil); r.status != http.StatusNotFound && r.status != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d %s", route, r.status, r)
		}
	}
}

// A mutation from another site is refused before it reaches any route, even with a valid session; reads and the
// app itself are served with the security headers.
func TestCrossSiteAndHeaders(t *testing.T) {
	app := newTestApp(t, nil)
	adm := app.setUp(t)
	req, _ := http.NewRequest("POST", app.url+"/api/admin/invites", strings.NewReader(`{"email":"x@kipitid.test"}`))
	req.Header.Set("Origin", "https://trek.example.com")
	req.Header.Set("Content-Type", "application/json")
	res, err := adm.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site invite: %d", res.StatusCode)
	}
	var pending []any
	adm.do("GET", "/api/admin/invites", nil, &pending)
	if len(pending) != 0 {
		t.Errorf("cross-site invite created: %v", pending)
	}
	for _, p := range []string{"/", "/admin", "/api/health"} {
		r := adm.do("GET", p, nil, nil)
		if r.status >= 300 || r.header.Get("X-Content-Type-Options") != "nosniff" || r.header.Get("Content-Security-Policy") == "" ||
			r.header.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: %d %v", p, r.status, r.header)
		}
	}
}
