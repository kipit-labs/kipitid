package oidc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"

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
		Scopes: []string{"openid"}, CodeChallenge: strings.Repeat("c", 43)}, "S256", "b1")
	if err != nil {
		t.Fatal(err)
	}
	// Signed out (or banned: auth.Authenticate says the same), to the sign-in page, which comes back.
	w := get(h, "/oidc/login?id="+r.ID, map[string]string{"Cookie": browserCookie + "=b1"})
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/?authRequest="+r.ID {
		t.Errorf("signed out: %d %v", w.Code, w.Header())
	}
	for name, cookie := range map[string]string{"no cookie": "", "another browser's": browserCookie + "=b2"} {
		if w := get(h, "/oidc/login?id="+r.ID, map[string]string{"Cookie": cookie}); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %v", name, w.Code, w.Header())
		}
	}
}

// authorize names the browser in a cookie of its own, HttpOnly and lasting as long as a request; the browser's
// other tabs keep theirs.
func TestBrowserCookie(t *testing.T) {
	h, _ := newHandler(t, "")
	authorize := "/oidc/authorize?client_id=trek&response_type=code&scope=openid&state=s&redirect_uri=" +
		url.QueryEscape(trek.RedirectURIs[0]) + "&code_challenge_method=S256&code_challenge=" + strings.Repeat("c", 43)
	w := get(h, authorize, nil)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusFound || len(cookies) != 1 {
		t.Fatalf("authorize: %d %v", w.Code, w.Header())
	}
	c := cookies[0]
	if c.Name != browserCookie || len(c.Value) != 43 || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" ||
		c.MaxAge != int(provider.AuthRequestTTL.Seconds()) {
		t.Errorf("cookie = %+v", c)
	}
	if again := get(h, authorize, map[string]string{"Cookie": c.Name + "=" + c.Value}).Result().Cookies(); again[0].Value != c.Value {
		t.Errorf("another tab changed the value: %s, then %s", c.Value, again[0].Value)
	}
	if again := get(h, authorize, map[string]string{"Cookie": c.Name + "=short"}).Result().Cookies(); len(again[0].Value) != 43 {
		t.Errorf("a planted short value kept: %s", again[0].Value)
	}
	if name := (&handler{opts: Options{SecureCookies: true}}).cookieName(); name != "__Host-"+browserCookie {
		t.Errorf("over HTTPS, the cookie is %s", name)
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

// A caller gets only so far: a big body is cut off, and an address making sign-in requests nonstop is stopped.
func TestBounds(t *testing.T) {
	h, _ := newHandler(t, "")
	body := strings.NewReader("grant_type=authorization_code&code=" + strings.Repeat("x", maxBody))
	r := httptest.NewRequest("POST", "/oidc/token", body)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth("trek", trek.Secrets[0])
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code < 400 || w.Code == http.StatusInternalServerError {
		t.Errorf("a big body: %d %s", w.Code, w.Body)
	}

	authorize := "/oidc/authorize?client_id=trek&response_type=code&scope=openid&state=s&redirect_uri=" +
		url.QueryEscape(trek.RedirectURIs[0]) + "&code_challenge_method=S256&code_challenge=" + strings.Repeat("c", 43)
	for i := range authorizeLimit {
		if w := get(h, authorize, nil); w.Code != http.StatusFound {
			t.Fatalf("request %d: %d", i, w.Code)
		}
	}
	if w := get(h, authorize, nil); w.Code != http.StatusTooManyRequests {
		t.Errorf("past the limit: %d", w.Code)
	}
}

// The app hears when kipitid is too busy, or the request too big, at its redirect URI.
func TestAuthorizeRefused(t *testing.T) {
	_, svc := newHandler(t, "")
	s, ctx := &storage{svc: svc}, context.WithValue(context.Background(), browserKey{}, "b1")
	_, err := s.CreateAuthRequest(ctx, &zoidc.AuthRequest{ClientID: "trek", State: strings.Repeat("s", 513),
		CodeChallenge: strings.Repeat("c", 43), CodeChallengeMethod: "S256"}, "")
	for want, err := range map[string]error{"invalid_request": err, "temporarily_unavailable": authorizeError(provider.ErrBusy)} {
		if e := (*zoidc.Error)(nil); !errors.As(err, &e) || string(e.ErrorType) != want {
			t.Errorf("%s: %v", want, err)
		}
	}
	if err := authorizeError(errors.New("disk full")); err == nil || err.Error() != "disk full" {
		t.Errorf("another error: %v", err)
	}
}

// Tokens go only where they don't leak: never in a URL (logs, Referer), and only the code and refresh grants are
// served.
func TestRefusedBeforeOP(t *testing.T) {
	h, _ := newHandler(t, "")
	if w := get(h, "/oidc/userinfo?access_token=leaked", nil); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_request") {
		t.Errorf("an access token in the query: %d %s", w.Code, w.Body)
	}
	for _, grant := range []string{"client_credentials", "password", "urn:ietf:params:oauth:grant-type:jwt-bearer",
		"urn:ietf:params:oauth:grant-type:token-exchange", "urn:ietf:params:oauth:grant-type:device_code"} {
		r := httptest.NewRequest("POST", "/oidc/token", strings.NewReader(url.Values{"grant_type": {grant}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetBasicAuth("trek", trek.Secrets[0])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"unsupported_grant_type"`) {
			t.Errorf("grant %q: %d %s", grant, w.Code, w.Body)
		}
	}
}

// What kipitid doesn't do answers so, whoever asks; a token it doesn't know revokes nothing, as RFC 7009 answers.
func TestUnsupported(t *testing.T) {
	_, svc := newHandler(t, "")
	s, ctx := &storage{svc: svc}, context.Background()
	if _, _, _, err := s.CreateAccessAndRefreshTokens(ctx, nil, ""); err == nil {
		t.Error("refresh tokens of another grant")
	}
	if _, err := s.TokenRequestByRefreshToken(ctx, ""); err == nil {
		t.Error("an unknown refresh token")
	}
	if _, _, err := s.GetRefreshTokenInfo(ctx, "", ""); err == nil {
		t.Error("an unknown refresh token's info")
	}
	if s.RevokeToken(ctx, "", "", "") != nil {
		t.Error("revoking nothing")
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

// The consent screen is the signed-in browser's, and its answer comes from kipitid's own page only: another site's
// form can't grant an app for the person. The flows themselves are journey_consent_test.go's.
func TestConsentRoutes(t *testing.T) {
	h, _ := newHandler(t, "")
	if w := get(h, "/oidc/consent?id=nope", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("screen signed out: %d %s", w.Code, w.Body)
	}
	for name, c := range map[string]struct {
		origin string
		status int
	}{
		"no origin":      {"", http.StatusForbidden},
		"another site":   {"https://evil.example", http.StatusForbidden},
		"a bad origin":   {"::", http.StatusForbidden},
		"kipitid's page": {"http://example.com", http.StatusUnauthorized},
	} {
		r := httptest.NewRequest("POST", "/oidc/consent", strings.NewReader("id=nope"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.status {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}
