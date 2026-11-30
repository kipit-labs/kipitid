package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"github.com/zitadel/oidc/v3/pkg/oidc"

	"github.com/kipit-labs/kipitid/internal/config"
)

// refresh uses token at the token endpoint and returns the next one with the new ID token's claims, or the error.
func refresh(t *testing.T, party rp.RelyingParty, token string) (string, *oidc.IDTokenClaims, string) {
	t.Helper()
	tokens, err := rp.RefreshTokens[*oidc.IDTokenClaims](context.Background(), party, token, "", "")
	if err != nil {
		if !strings.Contains(err.Error(), "invalid_grant") {
			t.Fatalf("refresh: %v", err)
		}
		return "", nil, "invalid_grant"
	}
	return tokens.RefreshToken, tokens.IDTokenClaims, ""
}

// An oidc app asking for offline_access, once the person allowed it, gets a refresh token: each use gives new tokens
// for the same person and session, and the next refresh token. A used one coming back ends the family, in the audit
// log. The family also ends when the app revokes it (RFC 7009), the person takes the app back, signs out of kipitid,
// or is banned. A kipit app never gets one.
func TestJourneyRefreshTokens(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withGrafana(c) })
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	b := app.browser(t)
	b.signIn("ana@kipitid.test")
	ana := b.me()
	grafana := app.appAs(t, "grafana", grafanaSecret, "openid", "offline_access")
	f := newFlow("refresh")
	signIn := func(asks bool) string {
		t.Helper()
		at := authorize(t, b, grafana, f)
		if asks {
			at = consent(t, b, at)
		}
		tokens, e := exchange(t, grafana, code(t, at, f), f)
		if e != "" || tokens.RefreshToken == "" {
			t.Fatalf("sign in: %s, refresh token %q", e, tokens.RefreshToken)
		}
		return tokens.RefreshToken
	}

	at := authorize(t, b, grafana, f)
	var screen struct{ Scopes []string }
	b.do("GET", "/oidc/consent?id="+consentRequest(t, at), nil, &screen)
	if !slices.Contains(screen.Scopes, "offline_access") {
		t.Errorf("the consent screen's scopes %v", screen.Scopes)
	}
	first := signIn(true)
	second, claims, e := refresh(t, grafana, first)
	if e != "" || second == first || claims.Subject != ana.ID || claims.SessionID != b.sessionID() || claims.Nonce != "" {
		t.Fatalf("refreshed: %q, %+v, %s", second, claims, e)
	}
	third, _, e := refresh(t, grafana, second)
	if e != "" {
		t.Fatalf("refreshed again: %s", e)
	}
	if _, _, e := refresh(t, grafana, first); e != "invalid_grant" {
		t.Errorf("a used token: %s", e)
	}
	if _, _, e := refresh(t, grafana, third); e != "invalid_grant" {
		t.Errorf("the family after a reuse: %s", e)
	}
	if !has(audit(t, admin), "refresh_reused", "ana@kipitid.test") {
		t.Error("no refresh_reused in the audit log")
	}

	for _, c := range []struct {
		name  string
		asks  bool // the consent screen, the grant taken back before
		end   func(token string)
		after func()
	}{
		{"the app revoked it", false, func(token string) {
			if err := rp.RevokeToken(context.Background(), grafana, token, "refresh_token"); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"the app taken back", false, func(string) {
			want(t, "take the app back", b.do("DELETE", "/api/me/apps/grafana", nil, nil), http.StatusNoContent)
		}, nil},
		{"signed out", true, func(string) {
			want(t, "sign out", b.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
		}, func() { b.signIn("ana@kipitid.test") }},
	} {
		token := signIn(c.asks)
		c.end(token)
		if _, _, e := refresh(t, grafana, token); e != "invalid_grant" {
			t.Errorf("%s: %s", c.name, e)
		}
		if c.after != nil {
			c.after()
		}
	}

	token := signIn(false)
	stranger := app.appAs(t, "grafana", "not-grafana-secret-0123456789abcdef01", "openid")
	if err := rp.RevokeToken(context.Background(), stranger, token, "refresh_token"); err == nil {
		t.Error("revoked with a wrong secret")
	}
	if _, _, e := refresh(t, grafana, token); e != "" {
		t.Fatalf("after a revocation with a wrong secret: %s", e)
	}
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+ana.ID+"/ban", map[string]string{"reason": "spam"}, nil), http.StatusNoContent)
	if _, _, e := refresh(t, grafana, token); e != "invalid_grant" {
		t.Errorf("banned: %s", e)
	}

	admin2 := app.browser(t)
	admin2.signIn("admin@kipitid.test")
	trek := app.app(t, appSecret, "openid", "offline_access")
	kf := newFlow("kipit")
	if tokens, e := exchange(t, trek, code(t, authorize(t, admin2, trek, kf), kf), kf); e != "" || tokens.RefreshToken != "" {
		t.Errorf("a kipit app: %s, refresh token %q", e, tokens.RefreshToken)
	}
}
