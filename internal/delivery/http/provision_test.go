package http

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// fakeProvisions takes "key" as the secret and has one app, "chat"; what it was asked lands in got.
type fakeProvisions struct{ got provider.ProvisionRequest }

func (f *fakeProvisions) check(secret, id string) error {
	if secret != "key" {
		return provider.ErrProvisionRefused
	}
	if id != "chat" {
		return domain.ErrNotFound
	}
	return nil
}

func (f *fakeProvisions) Provision(_ context.Context, secret string, req provider.ProvisionRequest) (string, string, error) {
	f.got = req
	return "chat", "s3cret", f.check(secret, "chat")
}

func (f *fakeProvisions) ProvisionedClient(_ context.Context, secret, id string) (provider.AdminClient, error) {
	return provider.AdminClient{ID: id, Provisioned: true}, f.check(secret, id)
}

func (f *fakeProvisions) Unprovision(_ context.Context, secret, id string) error {
	if id == "panel" {
		return provider.ErrNotProvisioned
	}
	return f.check(secret, "chat")
}

func (f *fakeProvisions) SetProvisionedAccess(_ context.Context, secret, id string, access provider.Access) (provider.AdminClient, error) {
	return provider.AdminClient{ID: id, Restricted: access.Restricted, AllowedGroups: access.AllowedGroups}, f.check(secret, id)
}

func (f *fakeProvisions) ProvisionGroups(_ context.Context, secret string) ([]string, error) {
	return []string{"family"}, f.check(secret, "chat")
}

// Off (no KIPITID_PROVISION_SECRET, or OpenID Connect off), the routes aren't there.
func TestProvisionOff(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	for _, r := range []req{
		{method: "POST", path: "/api/provision/clients", body: `{}`},
		{method: "GET", path: "/api/provision/clients/chat"},
		{method: "DELETE", path: "/api/provision/clients/chat"},
		{method: "PUT", path: "/api/provision/clients/chat/access", body: `{}`},
		{method: "GET", path: "/api/provision/groups"},
	} {
		r.header = map[string]string{"Authorization": "Bearer key"}
		want(t, r.method+" off", do(a, r), http.StatusNotFound, "not_found")
	}
}

// The provision routes take the secret as a bearer token, without a session or CSRF token; wrong secrets count
// against the caller's address.
func TestProvisionRoutes(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	f := &fakeProvisions{}
	a.SetProvisions(f)
	key := map[string]string{"Authorization": "Bearer key"}

	w := do(a, req{method: "POST", path: "/api/provision/clients", header: key,
		body: `{"profile":"kipit","clientId":"chat","name":"Chat","appUrl":"https://chat.example.com"}`})
	var made struct{ ClientID, ClientSecret string }
	if _ = json.Unmarshal(w.Body.Bytes(), &made); w.Code != http.StatusCreated || made.ClientID != "chat" || made.ClientSecret != "s3cret" ||
		!reflect.DeepEqual(f.got, provider.ProvisionRequest{Profile: "kipit", ClientID: "chat", Name: "Chat", AppURL: "https://chat.example.com"}) {
		t.Errorf("provision = %d %s, asked %+v", w.Code, w.Body, f.got)
	}
	want(t, "not JSON", do(a, req{method: "POST", path: "/api/provision/clients", header: key, body: `nope`}), http.StatusBadRequest, "invalid_body")
	if w := do(a, req{method: "PUT", path: "/api/provision/clients/chat/access", header: key, body: `{"restricted":true,"allowedGroups":["family"]}`}); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"restricted":true,"allowedGroups":["family"]`) {
		t.Errorf("access = %d %s", w.Code, w.Body)
	}
	if w := do(a, req{method: "GET", path: "/api/provision/groups", header: key}); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `["family"]` {
		t.Errorf("groups = %d %s", w.Code, w.Body)
	}
	want(t, "the groups without the secret", do(a, req{method: "GET", path: "/api/provision/groups"}), http.StatusUnauthorized, "provision_refused")
	if w := do(a, req{method: "GET", path: "/api/provision/clients/chat", header: key}); w.Code != http.StatusOK {
		t.Errorf("get = %d %s", w.Code, w.Body)
	}
	want(t, "get unknown", do(a, req{method: "GET", path: "/api/provision/clients/nope", header: key}), http.StatusNotFound, "not_found")
	if w := do(a, req{method: "DELETE", path: "/api/provision/clients/chat", header: key}); w.Code != http.StatusNoContent {
		t.Errorf("delete = %d %s", w.Code, w.Body)
	}
	want(t, "delete a panel app", do(a, req{method: "DELETE", path: "/api/provision/clients/panel", header: key}), http.StatusForbidden, "not_provisioned")

	for _, h := range []map[string]string{nil, {"Authorization": "key"}, {"Authorization": "Bearer wrong"}} {
		want(t, "secret "+h["Authorization"], do(a, req{method: "GET", path: "/api/provision/clients/chat", header: h}), http.StatusUnauthorized, "provision_refused")
	}
	other := req{method: "DELETE", path: "/api/provision/clients/chat", header: map[string]string{"Authorization": "Bearer wrong"}, remote: "192.0.2.9:1"}
	for range 30 {
		want(t, "a wrong secret", do(a, other), http.StatusUnauthorized, "provision_refused")
	}
	other.header = key
	want(t, "the 31st try, right secret", do(a, other), http.StatusTooManyRequests, "too_many_attempts")
	want(t, "another address", do(a, req{method: "GET", path: "/api/provision/clients/chat", header: key}), http.StatusOK, "")
}
