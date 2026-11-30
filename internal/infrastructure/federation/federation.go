// Package federation signs people in at external OpenID Connect providers, kipitid being their client: go-oidc and
// oauth2 do the protocol.
package federation

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// timeout bounds a request to a provider (discovery, keys, code exchange).
const timeout = 15 * time.Second

var scopes = []string{oidc.ScopeOpenID, "email", "profile"}

type Federation struct {
	http *http.Client

	mu sync.Mutex
	// providers are the discovered ones, by issuer (go-oidc refetches rotated keys itself).
	providers map[string]*provider
}

type provider struct {
	oidc *oidc.Provider
	// issParam: the provider sends iss in every authorization response (RFC 9207), so one without it is refused.
	issParam bool
}

var _ domain.Federation = (*Federation)(nil)

// New reaches providers with hc; nil is a client with a timeout that follows redirects on the same scheme and host
// only, so an admin's issuer can't bounce kipitid's requests to another (internal) address.
func New(hc *http.Client) *Federation {
	if hc == nil {
		hc = &http.Client{Timeout: timeout, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if from := via[0].URL; req.URL.Scheme != from.Scheme || req.URL.Host != from.Host || len(via) >= 10 {
				return fmt.Errorf("redirect from %s to %s refused", from, req.URL)
			}
			return nil
		}}
	}
	return &Federation{http: hc, providers: map[string]*provider{}}
}

func (f *Federation) ctx(ctx context.Context) context.Context { return oidc.ClientContext(ctx, f.http) }

func (f *Federation) Discover(ctx context.Context, issuer string) error {
	_, err := f.discover(ctx, issuer)
	return err
}

// provider is issuer's discovery document, fetched once it answers.
func (f *Federation) provider(ctx context.Context, issuer string) (*provider, error) {
	f.mu.Lock()
	p := f.providers[issuer]
	f.mu.Unlock()
	if p != nil {
		return p, nil
	}
	return f.discover(ctx, issuer)
}

func (f *Federation) discover(ctx context.Context, issuer string) (*provider, error) {
	op, err := oidc.NewProvider(f.ctx(ctx), issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrProviderDown, err)
	}
	var meta struct {
		IssParam bool   `json:"authorization_response_iss_parameter_supported"`
		Keys     string `json:"jwks_uri"`
	}
	if err := op.Claims(&meta); err != nil {
		return nil, fmt.Errorf("%w: %w", domain.ErrProviderDown, err)
	}
	for _, e := range []string{op.Endpoint().AuthURL, op.Endpoint().TokenURL, meta.Keys} {
		if !reachable(issuer, e) {
			return nil, fmt.Errorf("%w: endpoint %q is neither HTTPS nor on the loopback with the issuer", domain.ErrProviderDown, e)
		}
	}
	p := &provider{oidc: op, issParam: meta.IssParam}
	f.mu.Lock()
	f.providers[issuer] = p
	f.mu.Unlock()
	return p, nil
}

// reachable is whether kipitid may send people or requests to endpoint, of issuer's discovery: over HTTPS, or on the
// loopback when the issuer is (a provider on the same machine, or a test).
func reachable(issuer, endpoint string) bool {
	e, err := url.Parse(endpoint)
	if err != nil || e.Host == "" {
		return false
	}
	if e.Scheme == "https" {
		return true
	}
	i, err := url.Parse(issuer)
	return err == nil && e.Scheme == "http" && loopback(i.Hostname()) && loopback(e.Hostname())
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func oauth(p domain.ExternalProvider, op *provider, secret, redirectURL string) *oauth2.Config {
	return &oauth2.Config{ClientID: p.ClientID, ClientSecret: secret, Endpoint: op.oidc.Endpoint(), RedirectURL: redirectURL,
		Scopes: scopes}
}

func (f *Federation) AuthURL(ctx context.Context, p domain.ExternalProvider, fl domain.ExternalFlow) (string, error) {
	op, err := f.provider(ctx, p.Issuer)
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(fl.Verifier), oidc.Nonce(fl.Nonce)}
	if fl.Fresh {
		// max_age also makes the provider say when the credentials were given (auth_time).
		opts = append(opts, oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0"))
	}
	return oauth(p, op, "", fl.RedirectURL).AuthCodeURL(fl.State, opts...), nil
}

func (f *Federation) Finish(ctx context.Context, p domain.ExternalProvider, secret string, fl domain.ExternalFlow,
	resp url.Values) (domain.ExternalClaims, error) {
	op, err := f.provider(ctx, p.Issuer)
	if err != nil {
		return domain.ExternalClaims{}, err
	}
	// RFC 9207: a response from another provider (mix-up) names its own issuer, or none.
	if iss := resp.Get("iss"); iss != p.Issuer && (iss != "" || op.issParam) {
		return refused("the response names issuer %q", iss)
	}
	if e := resp.Get("error"); e != "" {
		return refused("%s: %s", e, resp.Get("error_description"))
	}
	hctx := f.ctx(ctx)
	tok, err := oauth(p, op, secret, fl.RedirectURL).Exchange(hctx, resp.Get("code"), oauth2.VerifierOption(fl.Verifier))
	if err != nil {
		return refused("code exchange: %v", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return refused("no ID token")
	}
	idt, err := op.oidc.Verifier(&oidc.Config{ClientID: p.ClientID}).Verify(hctx, raw)
	if err != nil {
		return refused("ID token: %v", err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(fl.Nonce)) != 1 {
		return refused("the ID token is for another sign-in")
	}
	if idt.Subject == "" {
		return refused("the ID token names no subject")
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified any    `json:"email_verified"`
		Name          string `json:"name"`
		Username      string `json:"preferred_username"`
		AuthTime      int64  `json:"auth_time"`
	}
	if err := idt.Claims(&claims); err != nil {
		return refused("ID token claims: %v", err)
	}
	c := domain.ExternalClaims{Subject: idt.Subject, Email: claims.Email, Name: claims.Name,
		Username: claims.Username,
		// Some providers send "true" as a string; anything else is unverified.
		EmailVerified: claims.EmailVerified == true || claims.EmailVerified == "true"}
	if claims.AuthTime > 0 {
		c.AuthTime = time.Unix(claims.AuthTime, 0)
	}
	return c, nil
}

func refused(format string, args ...any) (domain.ExternalClaims, error) {
	return domain.ExternalClaims{}, fmt.Errorf("%w: %s", domain.ErrProviderRefused, fmt.Sprintf(format, args...))
}
