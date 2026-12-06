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
	for _, r := range []req{
		{method: "PUT", path: "/api/admin/clients/wiki", body: `{}`},
		{method: "DELETE", path: "/api/admin/clients/wiki"},
		{method: "POST", path: "/api/admin/clients/wiki/secret", body: `{}`},
		{method: "DELETE", path: "/api/admin/clients/wiki/old-secret"},
	} {
		r.cookie = admin
		want(t, r.method+" "+r.path, do(a, r), http.StatusNotFound, "not_found")
	}
}

// Without OpenID Connect there is nothing to connect an app to: the connect routes say so.
func TestConnectOff(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	want(t, "preview", do(a, req{method: "GET", path: "/api/admin/connect?app_url=https://chat.example.com", cookie: admin}), http.StatusBadRequest, "oidc_off")
	want(t, "approve", do(a, req{method: "POST", path: "/api/admin/connect", body: `{}`, cookie: admin}), http.StatusBadRequest, "oidc_off")
	want(t, "approve, not JSON", do(a, req{method: "POST", path: "/api/admin/connect", body: `nope`, cookie: admin}), http.StatusBadRequest, "invalid_body")
	want(t, "exchange", do(a, req{method: "POST", path: "/api/connect/token", body: `{}`}), http.StatusBadRequest, "oidc_off")
}
