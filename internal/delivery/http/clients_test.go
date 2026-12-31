package http

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// Without OpenID Connect (no KIPITID_SECRET_KEY), the panel lists no app and refuses to add one; the rest is not found.
func TestClientsOff(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	if w := do(a, req{method: "GET", path: "/api/admin/clients", cookie: admin}); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("list: %d %s", w.Code, w.Body)
	}
	want(t, "add", do(a, req{method: "POST", path: "/api/admin/clients", body: `{"id":"wiki","redirectURIs":["https://wiki.example.com/cb"]}`, cookie: admin}),
		http.StatusBadRequest, "oidc_off")
	if w := do(a, req{method: "GET", path: "/api/admin/shared-groups", cookie: admin}); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("groups: %d %s", w.Code, w.Body)
	}
	want(t, "a group that isn't JSON", do(a, req{method: "POST", path: "/api/admin/shared-groups", body: `family`, cookie: admin}),
		http.StatusBadRequest, "invalid_body")
	want(t, "add a group", do(a, req{method: "POST", path: "/api/admin/shared-groups", body: `{"name":"family"}`, cookie: admin}),
		http.StatusBadRequest, "oidc_off")
	for _, r := range []req{
		{method: "PUT", path: "/api/admin/clients/wiki", body: `{}`},
		{method: "DELETE", path: "/api/admin/clients/wiki"},
		{method: "PUT", path: "/api/admin/clients/wiki/theme", body: `{"on":true}`},
		{method: "PUT", path: "/api/admin/clients/wiki/logo", body: `x`},
		{method: "DELETE", path: "/api/admin/clients/wiki/logo"},
		{method: "POST", path: "/api/admin/clients/wiki/secret", body: `{}`},
		{method: "DELETE", path: "/api/admin/clients/wiki/old-secret"},
		{method: "DELETE", path: "/api/admin/shared-groups/family"},
	} {
		r.cookie = admin
		want(t, r.method+" "+r.path, do(a, r), http.StatusNotFound, "not_found")
	}
}
