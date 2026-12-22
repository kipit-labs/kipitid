package accountshttp_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

func path(pattern string) string {
	return strings.NewReplacer("{id}", "0099", "{sid}", "0098", "{group}", "admin").Replace(pattern)
}

// Signed out, only the public routes answer; a member is refused every admin route before anything else.
func TestEveryRouteSignedOut(t *testing.T) {
	o := accountshttp.Options[user]{Home: &holder{}, UpdateMe: updateMe, Agents: tool}
	a := newApp(t, config{http: o})
	admin := a.setUp(t)
	member := invite(t, a, admin, "member@b.c")
	routes := o.Routes()
	if len(routes) != 74 {
		t.Errorf("%d routes", len(routes))
	}
	for _, route := range routes {
		method, pattern, ok := strings.Cut(route, " ")
		if !ok {
			method, pattern = "POST", route // /mcp, every method: its access token is the credential (TestAgentConnects)
			want(t, route, a.do(req{method: method, path: pattern, body: "{}"}), http.StatusUnauthorized, "signed_out")
			continue
		}
		if route == "POST /api/auth/logout" || route == "DELETE /api/me/sessions" || route == "DELETE /api/me" {
			continue // would end the sessions the other checks use
		}
		t.Run(route, func(t *testing.T) {
			r := a.do(req{method: method, path: path(pattern), body: "{}"})
			if signedOut := r.Code == http.StatusUnauthorized && code(r) == "signed_out"; signedOut == accountshttp.Public(route) {
				t.Errorf("signed out: %d %s", r.Code, r.Body)
			}
			r = a.do(req{method: method, path: path(pattern), body: "{}", cookie: member})
			if refused := r.Code == http.StatusForbidden && code(r) == "admin_only"; refused != strings.HasPrefix(pattern, "/api/admin/") {
				t.Errorf("member: %d %s", r.Code, r.Body)
			}
		})
	}
}

// Options leave out the routes of what the app doesn't have: answered as any unknown route, never by a handler.
func TestRoutesOff(t *testing.T) {
	all := accountshttp.Options[user]{Home: &holder{}, UpdateMe: updateMe, Agents: tool}.Routes()
	for name, c := range map[string]struct {
		o   accountshttp.Options[user]
		off []string
	}{
		"local login off": {accountshttp.Options[user]{LocalOff: true}, []string{"POST /api/auth/setup", "POST /api/auth/login",
			"POST /api/auth/register", "POST /api/auth/register/verify", "POST /api/auth/password/forgot", "POST /api/auth/password/reset",
			"POST /api/auth/recover/options", "POST /api/auth/recover", "POST /api/invites/preview", "POST /api/invites/accept",
			"POST /api/auth/passkey", "POST /api/auth/passkey/options", "POST /api/auth/new-account/options",
			"POST /api/auth/external/{id}/invite", "PUT /api/me/password", "PUT /api/me/email", "POST /api/me/email/confirm",
			"POST /api/admin/users/{id}/password-link",
			"GET /api/admin/invites", "POST /api/admin/invites", "DELETE /api/admin/invites/{id}"}},
		"passwords off": {accountshttp.Options[user]{PasswordsOff: true}, []string{"POST /api/auth/login", "POST /api/auth/password/reset",
			"POST " + accountshttp.LinkPath, "PUT /api/me/password"}},
		"no mail": {accountshttp.Options[user]{MailOff: true}, []string{"POST /api/auth/register/verify", "POST /api/me/email/confirm", "POST /api/auth/password/forgot",
			"POST /api/admin/users/{id}/recovery-link"}},
		"no passkeys": {accountshttp.Options[user]{PasskeysOff: true}, []string{"POST /api/auth/passkey", "POST /api/auth/recover/options",
			"POST /api/auth/recover", "POST /api/auth/mfa/options", "POST /api/auth/passkey/options", "POST /api/auth/new-account/options",
			"POST " + accountshttp.LinkPath + "/passkey/options", "POST " + accountshttp.LinkPath + "/passkey", "POST /api/me/mfa/options",
			"POST /api/me/passkeys/options", "POST /api/me/passkeys", "PATCH /api/me/passkeys/{id}", "DELETE /api/me/passkeys/{id}"}},
		"no providers": {accountshttp.Options[user]{ProvidersOff: true}, []string{"POST /api/auth/external/{id}/start",
			"POST /api/auth/external/{id}/invite", "GET " + accountshttp.CallbackPath, "POST /api/me/confirm", "GET /api/me/identities",
			"POST /api/me/identities", "DELETE /api/me/identities/{id}"}},
		"no home": {accountshttp.Options[user]{}, []string{"GET " + accountshttp.LinkPath, "POST " + accountshttp.LinkPath,
			"POST " + accountshttp.LinkPath + "/passkey/options", "POST " + accountshttp.LinkPath + "/passkey", "DELETE " + accountshttp.LinkPath}},
		"no agents": {accountshttp.Options[user]{}, []string{"POST /api/me/agents", "POST /api/me/agents/consent", "GET /api/me/agents",
			"DELETE /api/me/agents/{id}", "POST /api/auth/agents/token", "/mcp", "GET /.well-known/oauth-protected-resource",
			"GET /.well-known/oauth-protected-resource/mcp", "GET /.well-known/oauth-authorization-server"}},
		"no profile": {accountshttp.Options[user]{Home: &holder{}}, []string{"PATCH /api/me"}},
	} {
		t.Run(name, func(t *testing.T) {
			if c.o.Home == nil && name != "no home" {
				c.o.Home = &holder{}
			}
			if c.o.UpdateMe == nil && name != "no profile" {
				c.o.UpdateMe = updateMe
			}
			if name != "no agents" {
				c.o.Agents = tool
			}
			got := c.o.Routes()
			for _, r := range c.off {
				if slices.Contains(got, r) {
					t.Errorf("serves %s", r)
				}
			}
			for _, r := range all {
				if !slices.Contains(got, r) && !slices.Contains(c.off, r) {
					t.Errorf("left out %s", r)
				}
			}
			a := newApp(t, config{http: c.o})
			_, admin, err := a.svc.Setup(ctx, "setup", "admin@b.c", "Admin", "admin.b", pw)
			if err != nil {
				t.Fatal(err)
			}
			a.enroll(t, admin)
			method, pattern, _ := strings.Cut(c.off[0], " ")
			want(t, c.off[0], a.do(req{method: method, path: path(pattern), body: "{}", cookie: admin}), http.StatusNotFound, "not_found")
		})
	}
}

// The service's own rules still answer what the routes leave in: local login off refuses the password it still
// serves a route for when the app didn't turn the route off.
func TestRouteOnServiceOff(t *testing.T) {
	a := newApp(t, config{opts: accounts.Options[user]{PasswordsOff: true}})
	want(t, "login", a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"a@b.c","password":"x"}`}), http.StatusForbidden, "passwords_off")
}
