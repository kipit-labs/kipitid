package http

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

type fakeGrants struct {
	apps    []provider.App
	revoked []string
	err     error
}

func (f *fakeGrants) Back(_ context.Context, u domain.User, id string) (provider.Back, error) {
	if id != "grafana" || f.err != nil {
		return provider.Back{}, cmp.Or(f.err, domain.ErrNotFound)
	}
	return provider.Back{Name: "Grafana for " + u.Email, URL: "https://grafana.example.com/"}, nil
}

func (f *fakeGrants) OpenApps(_ context.Context, u domain.User) ([]provider.OpenApp, error) {
	return []provider.OpenApp{{ID: "grafana", Name: "Grafana for " + u.Email, URL: "https://grafana.example.com/", Logo: "h1"}}, f.err
}

func (f *fakeGrants) ClientLogo(_ context.Context, _ domain.User, id string) ([]byte, string, error) {
	if id != "grafana" {
		return nil, "", auth.ErrNoLogo
	}
	return []byte("png"), "h1", f.err
}

func (f *fakeGrants) Apps(context.Context, domain.User) ([]provider.App, error) { return f.apps, f.err }

func (f *fakeGrants) RevokeApp(_ context.Context, u domain.User, id string) error {
	f.revoked = append(f.revoked, u.Email+" "+id)
	return f.err
}

// The account's apps: none without OpenID Connect; else the provider's, revoked as the signed-in person, and the way
// back to one, for them.
func TestMyApps(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	session := setUp(t, a)
	w := do(a, req{method: "GET", path: "/api/me/apps", cookie: session})
	if w.Code != http.StatusOK || w.Body.String() != "[]\n" {
		t.Fatalf("without apps: %d %s", w.Code, w.Body)
	}
	want(t, "revoke without apps", do(a, req{method: "DELETE", path: "/api/me/apps/grafana", cookie: session}), http.StatusNotFound, "not_found")
	want(t, "back without apps", do(a, req{method: "GET", path: "/api/me/back/grafana", cookie: session}), http.StatusNotFound, "not_found")

	g := &fakeGrants{apps: []provider.App{{ID: "grafana", Name: "Grafana", Scopes: []string{"openid"}, At: time.Unix(0, 0).UTC()}}}
	a.SetGrants(g)
	w = do(a, req{method: "GET", path: "/api/me/apps", cookie: session})
	if want := `[{"id":"grafana","name":"Grafana","scopes":["openid"],"grantedAt":"1970-01-01T00:00:00Z","skipsConsent":false}]` + "\n"; w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("apps: %d %s", w.Code, w.Body)
	}
	if w := do(a, req{method: "DELETE", path: "/api/me/apps/grafana", cookie: session}); w.Code != http.StatusNoContent || len(g.revoked) != 1 || g.revoked[0] != "admin@b.c grafana" {
		t.Errorf("revoke: %d %s, %v", w.Code, w.Body, g.revoked)
	}
	w = do(a, req{method: "GET", path: "/api/me/back/grafana", cookie: session})
	if want := `{"name":"Grafana for admin@b.c","url":"https://grafana.example.com/"}` + "\n"; w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("back: %d %s", w.Code, w.Body)
	}
	want(t, "back to no app", do(a, req{method: "GET", path: "/api/me/back/gitea", cookie: session}), http.StatusNotFound, "not_found")
	g.err = domain.ErrNotFound
	want(t, "revoke an app not granted", do(a, req{method: "DELETE", path: "/api/me/apps/gitea", cookie: session}), http.StatusNotFound, "not_found")
	g.err = errors.New("down")
	want(t, "storage down", do(a, req{method: "GET", path: "/api/me/apps", cookie: session}), http.StatusInternalServerError, "internal")
}

// The Apps page: no app without OpenID Connect; else those the person may open, each with its logo, which the browser
// keeps for good at the address carrying its hash.
func TestOpenApps(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	session := setUp(t, a)
	get := func(path string) *httptest.ResponseRecorder {
		return do(a, req{method: "GET", path: path, cookie: session})
	}
	if w := get("/api/me/open-apps"); w.Code != http.StatusOK || w.Body.String() != "[]\n" {
		t.Errorf("without apps: %d %s", w.Code, w.Body)
	}
	want(t, "a logo without apps", get("/api/me/open-apps/grafana/logo"), http.StatusNotFound, "not_found")

	g := &fakeGrants{}
	a.SetGrants(g)
	if w, want := get("/api/me/open-apps"), `[{"id":"grafana","name":"Grafana for admin@b.c","url":"https://grafana.example.com/","logo":"h1"}]`+"\n"; w.Code != http.StatusOK || w.Body.String() != want {
		t.Errorf("apps: %d %s", w.Code, w.Body)
	}
	for v, cache := range map[string]string{"?v=h1": "private, max-age=31536000, immutable", "?v=old": "no-cache", "": "no-cache"} {
		w := get("/api/me/open-apps/grafana/logo" + v)
		if w.Code != http.StatusOK || w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != cache {
			t.Errorf("logo%s: %d %s %v", v, w.Code, w.Body, w.Header())
		}
	}
	want(t, "no logo", get("/api/me/open-apps/gitea/logo"), http.StatusNotFound, "no_logo")
	g.err = errors.New("down")
	want(t, "storage down", get("/api/me/open-apps"), http.StatusInternalServerError, "internal")
}
