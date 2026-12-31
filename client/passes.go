package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Passes: an app asking another for something as a person signed in to it. kipitid signs a pass for that one app, which
// checks it with VerifyPass and answers as it would the person themselves.

// PassType is a pass's typ header: an ID token has another, or none.
const PassType = "kipitid-pass+jwt"

// PassIssuer is the iss of the passes of the kipitid at issuer: not issuer itself, so nothing takes one for an ID or
// access token.
func PassIssuer(issuer string) string { return strings.TrimSuffix(issuer, "/") + "/passes" }

// passMargin is how long before its end a kept pass is replaced: a request started with it must get there.
const passMargin = 30 * time.Second

// CallableApp is an app an admin let this one call.
type CallableApp struct {
	// ID is its client id, the App of a PassRequest. The operator picks it: ask the app which one it is.
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is its address, without a trailing slash.
	URL   string `json:"url"`
	Write bool   `json:"write"`
}

// PassRequest asks to act in App as Subject, who signed in here from their kipitid session SID (Identity.SID).
type PassRequest struct {
	Subject string `json:"subject"`
	SID     string `json:"sid"`
	App     string `json:"app"`
	// Write asks to change things too: only for the request that does.
	Write bool `json:"write"`
}

// Pass is a bearer token for the app at URL. It lives in memory only, and never reaches a browser.
type Pass struct {
	Token     string    `json:"token"`
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// PassExtra are a pass's claims besides the standard ones.
type PassExtra struct {
	Caller string `json:"client_id"`
	Write  bool   `json:"write"`
}

// PassClaims is what a verified pass says: the app Caller asks as Subject. Whether they may see or change what it is
// about is this app's own rules, as for any request of theirs; a Subject banned here is refused as anywhere else.
type PassClaims struct {
	Subject string
	Caller  string
	Write   bool
}

// CallableApps are the apps an admin let this one call.
func (c *Client) CallableApps(ctx context.Context) ([]CallableApp, error) {
	var out []CallableApp
	return out, c.call(ctx, http.MethodGet, "/apps", nil, &out)
}

// Pass is a pass for r, the last one while it is good. kipitid refusing is an *APIError: "call_refused" (no admin let this
// app), "session_over" (the person must sign in again), "no_access" or "mfa_required" (they may not use that app).
func (c *Client) Pass(ctx context.Context, r PassRequest) (Pass, error) {
	good := func(p Pass) bool { return c.now().Add(passMargin).Before(p.ExpiresAt) }
	c.passMu.Lock()
	p, ok := c.passes[r]
	c.passMu.Unlock()
	if ok && good(p) {
		return p, nil
	}
	p = Pass{}
	if err := c.call(ctx, http.MethodPost, "/passes", r, &p); err != nil {
		return Pass{}, err
	}
	c.passMu.Lock()
	defer c.passMu.Unlock()
	for old, kept := range c.passes {
		if !good(kept) {
			delete(c.passes, old)
		}
	}
	c.passes[r] = p
	return p, nil
}

// VerifyPass reads a pass another app sent this one: signed by kipitid, for this app, still good. Anything else is
// ErrRefused; ErrUnavailable while kipitid was never reached.
func (c *Client) VerifyPass(ctx context.Context, token string) (PassClaims, error) {
	p, err := c.provider(ctx)
	if err != nil {
		return PassClaims{}, err
	}
	if typ := tokenType(token); typ != PassType {
		return PassClaims{}, refused("a pass of type %q", typ)
	}
	t, err := oidc.NewVerifier(PassIssuer(c.cfg.Issuer), p.keys, &oidc.Config{ClientID: c.cfg.ClientID,
		SupportedSigningAlgs: []string{oidc.RS256}, Now: c.now}).Verify(c.ctx(ctx), token)
	if err != nil {
		return PassClaims{}, fmt.Errorf("%w: pass: %w", ErrRefused, err)
	}
	var extra PassExtra
	if err := t.Claims(&extra); err != nil || t.Subject == "" || extra.Caller == "" {
		return PassClaims{}, refused("a pass without its person or app")
	}
	return PassClaims{Subject: t.Subject, Caller: extra.Caller, Write: extra.Write}, nil
}

// tokenType is a JWT's typ header, not verified yet; "" when it has none or isn't one.
func tokenType(token string) string {
	head, _, _ := strings.Cut(token, ".")
	raw, _ := base64.RawURLEncoding.DecodeString(head)
	var h struct {
		Type string `json:"typ"`
	}
	_ = json.Unmarshal(raw, &h)
	return h.Type
}
