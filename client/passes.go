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
	// Full is whether an admin let this one do all the person could there (PassRequest.Full).
	Full bool `json:"full"`
}

// PassRequest asks to act in App as Subject, who signed in here from their kipitid session SID (Identity.SID).
type PassRequest struct {
	Subject string `json:"subject"`
	SID     string `json:"sid"`
	App     string `json:"app"`
	// Write asks to change things too: only for the request that does.
	Write bool `json:"write"`
	// Full asks for a pass the app takes as the person signed in, on every route but their account's and the admin's: for
	// an app that is the others' screens. It writes too.
	Full bool `json:"full,omitempty"` // left out to a kipitid that doesn't know it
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
	// Those of a full one: the kipitid session it is for, and the person as an ID token says them.
	Full     bool   `json:"full,omitempty"`
	SID      string `json:"sid,omitempty"`
	Email    string `json:"email,omitempty"`
	Name     string `json:"name,omitempty"`
	Username string `json:"preferred_username,omitempty"`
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

// ForgetPass has the next Pass for r ask kipitid again: the app refused the last one (the person signed out of another
// session since), or the person signed out here.
func (c *Client) ForgetPass(r PassRequest) {
	c.passMu.Lock()
	defer c.passMu.Unlock()
	delete(c.passes, r)
}

// VerifyPass reads a pass another app sent this one: signed by kipitid, for this app, still good. Anything else is
// ErrRefused; ErrUnavailable while kipitid was never reached.
func (c *Client) VerifyPass(ctx context.Context, token string) (PassClaims, error) {
	t, extra, err := c.verifyPass(ctx, token)
	if err != nil {
		return PassClaims{}, err
	}
	return PassClaims{Subject: t.Subject, Caller: extra.Caller, Write: extra.Write}, nil
}

// VerifyFullPass is who a full pass is for, as a sign-in would say it: it stands in for the session of an app that takes
// full passes (accountshttp.Options.Pass). Any other pass is ErrRefused, as is all VerifyPass refuses. AuthTime is when
// kipitid signed it, having checked the person's session then; Admin is never set.
func (c *Client) VerifyFullPass(ctx context.Context, token string) (Identity, error) {
	t, extra, err := c.verifyPass(ctx, token)
	if err != nil {
		return Identity{}, err
	}
	if !extra.Full {
		return Identity{}, refused("a pass that isn't full")
	}
	return Identity{Subject: t.Subject, Email: extra.Email, Name: extra.Name, Username: extra.Username, SID: extra.SID,
		AuthTime: t.IssuedAt}, nil
}

func (c *Client) verifyPass(ctx context.Context, token string) (*oidc.IDToken, PassExtra, error) {
	var extra PassExtra
	p, err := c.provider(ctx)
	if err != nil {
		return nil, extra, err
	}
	if typ := tokenType(token); typ != PassType {
		return nil, extra, refused("a pass of type %q", typ)
	}
	t, err := oidc.NewVerifier(PassIssuer(c.cfg.Issuer), p.keys, &oidc.Config{ClientID: c.cfg.ClientID,
		SupportedSigningAlgs: []string{oidc.RS256}, Now: c.now}).Verify(c.ctx(ctx), token)
	if err != nil {
		return nil, extra, fmt.Errorf("%w: pass: %w", ErrRefused, err)
	}
	if err := t.Claims(&extra); err != nil || t.Subject == "" || extra.Caller == "" {
		return nil, extra, refused("a pass without its person or app")
	}
	return t, extra, nil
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
