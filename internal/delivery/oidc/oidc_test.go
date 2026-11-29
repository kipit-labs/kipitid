package oidc

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/infrastructure/security"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

const issuer = "http://id.example.com"

var trek = domain.OIDCClient{ID: "trek", Secrets: []string{"0123456789abcdef0123456789abcdef"},
	RedirectURIs: []string{"https://trek.example.com/cb"}}

// newHandler serves the provider on a fresh SQLite database; session is the browser's session token.
func newHandler(t *testing.T, session string) (http.Handler, *provider.Service) {
	t.Helper()
	st, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "kipitid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	crypt, _ := age.New(age.NewIdentity())
	svc := provider.NewService(st, crypt, []domain.OIDCClient{trek}, log)
	if err := svc.EnsureKey(context.Background()); err != nil {
		t.Fatal(err)
	}
	authSvc := auth.NewService(st, security.NewBcryptHasher(4), nil, auth.Options{}, log)
	h, err := New(svc, authSvc, Options{Issuer: issuer + "/", SessionToken: func(*http.Request) string { return session }, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	return h, svc
}

func get(h http.Handler, target string, header map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", target, nil)
	for k, v := range header {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// Nothing is cached, and no other site's script may read an answer: apps call from their servers.
func TestHeaders(t *testing.T) {
	h, _ := newHandler(t, "")
	for _, p := range []string{"/.well-known/openid-configuration", "/oidc/keys"} {
		w := get(h, p, map[string]string{"Origin": "https://evil.example"})
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Errorf("%s: %d %v", p, w.Code, w.Header())
		}
	}
	if w := get(h, "/oidc/nope", nil); w.Code != http.StatusNotFound {
		t.Errorf("unknown route: %d", w.Code)
	}
}

func TestLogin(t *testing.T) {
	h, svc := newHandler(t, "")
	if w := get(h, "/oidc/login?id=nope", nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "sign in again") {
		t.Errorf("unknown request: %d %s", w.Code, w.Body)
	}
	r, err := svc.NewAuthRequest(context.Background(), domain.AuthRequest{ClientID: "trek", RedirectURI: trek.RedirectURIs[0],
		Scopes: []string{"openid"}, CodeChallenge: "c"}, "S256")
	if err != nil {
		t.Fatal(err)
	}
	// Signed out (or banned: auth.Authenticate says the same), to the sign-in page, which comes back.
	w := get(h, "/oidc/login?id="+r.ID, nil)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/?authRequest="+r.ID {
		t.Errorf("signed out: %d %v", w.Code, w.Header())
	}
}

// The issuer goes into the app's redirects, codes and errors alike, and nowhere else.
func TestWithIss(t *testing.T) {
	for loc, want := range map[string]string{
		"https://trek.example.com/cb?code=c&state=s":      "https://trek.example.com/cb?code=c&iss=http%3A%2F%2Fid.example.com&state=s",
		"https://trek.example.com/cb?error=access_denied": "https://trek.example.com/cb?error=access_denied&iss=http%3A%2F%2Fid.example.com",
		"/oidc/login?id=r1":                               "/oidc/login?id=r1",
		"https://trek.example.com/signed-out?state=bye":   "https://trek.example.com/signed-out?state=bye",
	} {
		w := httptest.NewRecorder()
		withIss(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, loc, http.StatusFound) }), issuer).
			ServeHTTP(w, httptest.NewRequest("GET", "/oidc/authorize", nil))
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("%s: Location %s, want %s", loc, got, want)
		}
	}
}

// What kipitid doesn't do answers so, whoever asks.
func TestUnsupported(t *testing.T) {
	_, svc := newHandler(t, "")
	s, ctx := &storage{svc: svc}, context.Background()
	if _, _, _, err := s.CreateAccessAndRefreshTokens(ctx, nil, ""); err == nil {
		t.Error("refresh tokens")
	}
	if _, err := s.TokenRequestByRefreshToken(ctx, ""); err == nil {
		t.Error("refresh grant")
	}
	if _, _, err := s.GetRefreshTokenInfo(ctx, "", ""); err == nil {
		t.Error("refresh token info")
	}
	if s.RevokeToken(ctx, "", "", "") == nil {
		t.Error("revocation")
	}
	if s.SetIntrospectionFromToken(ctx, nil, "", "", "") == nil || s.TerminateSession(ctx, "", "") == nil {
		t.Error("introspection or bare sign-out")
	}
	if _, err := s.GetKeyByIDAndClientID(ctx, "", ""); err == nil {
		t.Error("JWT profile keys")
	}
	if _, err := s.ValidateJWTProfileScopes(ctx, "", nil); err == nil {
		t.Error("JWT profile scopes")
	}
	if claims, err := s.GetPrivateClaimsFromScopes(ctx, "", "", nil); claims != nil || err != nil {
		t.Error("private claims")
	}
	if s.SetUserinfoFromScopes(ctx, nil, "", "", nil) != nil || s.Health(ctx) != nil {
		t.Error("deprecated userinfo or health")
	}
	if _, err := s.GetClientByClientID(ctx, "fit"); err == nil {
		t.Error("unknown client")
	}
}
