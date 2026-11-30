package http

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

type fakeGrants struct {
	apps    []provider.App
	revoked []string
	err     error
}

func (f *fakeGrants) Apps(context.Context, domain.User) ([]provider.App, error) { return f.apps, f.err }

func (f *fakeGrants) RevokeApp(_ context.Context, u domain.User, id string) error {
	f.revoked = append(f.revoked, u.Email+" "+id)
	return f.err
}

// The account's apps: none without OpenID Connect; else the provider's, revoked as the signed-in person.
func TestMyApps(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	session := setUp(t, a)
	w := do(a, req{method: "GET", path: "/api/me/apps", cookie: session})
	if w.Code != http.StatusOK || w.Body.String() != "[]\n" {
		t.Fatalf("without apps: %d %s", w.Code, w.Body)
	}
	want(t, "revoke without apps", do(a, req{method: "DELETE", path: "/api/me/apps/grafana", cookie: session}), http.StatusNotFound, "not_found")

	g := &fakeGrants{apps: []provider.App{{ID: "grafana", Name: "Grafana", Scopes: []string{"openid"}, At: time.Unix(0, 0).UTC()}}}
	a.SetGrants(g)
	w = do(a, req{method: "GET", path: "/api/me/apps", cookie: session})
	if want := `[{"id":"grafana","name":"Grafana","scopes":["openid"],"grantedAt":"1970-01-01T00:00:00Z","skipsConsent":false}]` + "\n"; w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("apps: %d %s", w.Code, w.Body)
	}
	if w := do(a, req{method: "DELETE", path: "/api/me/apps/grafana", cookie: session}); w.Code != http.StatusNoContent || len(g.revoked) != 1 || g.revoked[0] != "admin@b.c grafana" {
		t.Errorf("revoke: %d %s, %v", w.Code, w.Body, g.revoked)
	}
	g.err = domain.ErrNotFound
	want(t, "revoke an app not granted", do(a, req{method: "DELETE", path: "/api/me/apps/gitea", cookie: session}), http.StatusNotFound, "not_found")
	g.err = errors.New("down")
	want(t, "storage down", do(a, req{method: "GET", path: "/api/me/apps", cookie: session}), http.StatusInternalServerError, "internal")
}
