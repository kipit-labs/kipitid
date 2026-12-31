// Package client connects an app to kipitid: signing people in with the OpenID Connect code flow (PKCE S256, state,
// nonce, the issuer checked in the response per RFC 9207) and signing them out everywhere. It works with any OpenID
// Connect provider too, for sign-in only.
package client

import (
	"container/list"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// The routes an app serves Start and Callback on. The provider sends the browser back to AppURL+CallbackPath, and
// to AppURL+"/" once signed out: both go in the app's client at the provider (redirectURIs, postLogoutRedirectURIs).
const (
	StartPath    = "/api/auth/oidc/start"
	CallbackPath = "/api/auth/oidc/callback"
)

// timeout bounds a request to the provider (discovery, keys, code exchange).
const timeout = 15 * time.Second

// discoveryRetry is how long a failed discovery is given again before the provider is asked again.
const discoveryRetry = 5 * time.Second

// scopes are what an app asks for; a provider other than kipitid ignores groups or sends its own.
var scopes = []string{oidc.ScopeOpenID, "profile", "email", "groups"}

// Config is the app's client at the provider.
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	// AppURL is the app's public URL, without a trailing slash.
	AppURL string
	// SecureCookies marks the sign-in's cookie Secure: set it behind HTTPS.
	SecureCookies bool
	// HTTPClient reaches the provider; nil is a client with a timeout.
	HTTPClient *http.Client
}

// Identity is who the provider signed in, from a verified ID token.
type Identity struct {
	// Subject is the person's stable ID at the provider: the key to find them by.
	Subject string
	Email   string
	// EmailVerified is the provider's word: kipitid's is true once the email was shown to reach its owner. Never
	// link an existing account by an unverified email.
	EmailVerified bool
	Name          string
	// Username is the preferred_username, kipitid's username with the profile scope; "" until the person picks one.
	// It changes when they rename themselves: key them on Subject.
	Username string
	// Admin is whether the groups claim holds admin (admin everywhere) or <client ID>:admin (admin of this app).
	Admin bool
	// IDToken is the raw ID token: keep it with the app's session, SignOutURL needs it.
	IDToken string
	// AuthTime is when the person last proved who they are at the provider (auth_time); zero when it didn't say.
	// A sign-in started with ?prompt=login asks for a fresh one.
	AuthTime time.Time
	// SID is the provider's session the person signed in from (sid): keep it with the app's session, a
	// user.sessions_revoked naming it ends that one. Empty when the provider didn't say.
	SID string
	// MFA is the provider's word that a second factor passed at the sign-in (its amr holds "mfa", RFC 8176): an
	// app's admin rights take it (accounts.Identity.MFA). False when it didn't say.
	MFA bool
}

// App is what the app does with a sign-in.
type App interface {
	// SignIn finds the user by id.Subject, or creates them, sets their admin rights to id.Admin, and starts the
	// app's session on w (its cookie). The browser is then sent to the page the sign-in started from.
	SignIn(w http.ResponseWriter, r *http.Request, id Identity) error
	// Failed answers a sign-in that did not finish: err wraps one of the Err* of this package, or is what SignIn
	// returned.
	Failed(w http.ResponseWriter, r *http.Request, err error)
}

// Error is a sign-in that failed, with a stable Code for the app to translate.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

var (
	ErrUnavailable = &Error{Code: "oidc_unavailable", Msg: "the sign-in provider can't be reached: try again later"}
	ErrExpired     = &Error{Code: "oidc_expired", Msg: "this sign-in expired or was started in another browser: start again"}
	ErrRefused     = &Error{Code: "oidc_refused", Msg: "the sign-in provider refused the sign-in"}
)

// Codes are the codes of the Err*, each one the app translates.
var Codes = []string{ErrUnavailable.Code, ErrExpired.Code, ErrRefused.Code}

// Client signs people in to the app at the provider. The provider is discovered on first use, not at start, so
// the app starts while the provider is down.
type Client struct {
	cfg  Config
	app  App
	http *http.Client

	now func() time.Time

	mu sync.Mutex
	p  *provider
	// failed is the last discovery's error, given again until retryAt instead of asking the provider.
	failed  error
	retryAt time.Time

	// passes are those still good (Pass), by what they were asked for.
	passMu sync.Mutex
	passes map[PassRequest]Pass

	// links are the sign-ins held for the link step (link.go), by their cookie's hash; order has them oldest first.
	linkMu   sync.Mutex
	links    map[string]*list.Element
	order    *list.List
	maxLinks int
}

// provider is the discovery document, as far as the app needs it.
type provider struct {
	oidc *oidc.Provider
	// keys verify what the provider signs besides ID tokens (VerifyPass).
	keys oidc.KeySet
	// endSession is "" when the provider has no end_session_endpoint.
	endSession string
	// issParam: the provider sends iss in every authorization response (RFC 9207), so one without it is refused.
	issParam bool
}

func New(cfg Config, app App) *Client {
	cfg.AppURL = strings.TrimSuffix(cfg.AppURL, "/")
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	return &Client{cfg: cfg, app: app, http: hc, now: time.Now, passes: map[PassRequest]Pass{}, links: map[string]*list.Element{}, order: list.New(), maxLinks: maxLinks}
}

// ctx makes go-oidc and oauth2 use the client's HTTP client.
func (c *Client) ctx(ctx context.Context) context.Context {
	return oidc.ClientContext(ctx, c.http)
}

// provider discovers the provider once it is reachable, and keeps it (go-oidc refetches rotated keys itself). The lock
// isn't held while asking: a provider that is down or slow doesn't make every request wait in line. A failure is
// given again for discoveryRetry instead of asking again.
func (c *Client) provider(ctx context.Context) (*provider, error) {
	c.mu.Lock()
	p, failed := c.p, c.failed
	if failed != nil && !c.now().Before(c.retryAt) {
		failed = nil
	}
	c.mu.Unlock()
	if p != nil {
		return p, nil
	}
	if failed != nil {
		return nil, failed
	}
	p, err := c.discover(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil { // the request gave up, not the provider
			c.failed, c.retryAt = err, c.now().Add(discoveryRetry)
		}
		return nil, err
	}
	if c.p == nil {
		c.p = p
	}
	return c.p, nil
}

func (c *Client) discover(ctx context.Context) (*provider, error) {
	op, err := oidc.NewProvider(c.ctx(ctx), c.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	var meta struct {
		JWKS       string `json:"jwks_uri"`
		EndSession string `json:"end_session_endpoint"`
		IssParam   bool   `json:"authorization_response_iss_parameter_supported"`
	}
	if err := op.Claims(&meta); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	// The keys outlive this request, as go-oidc's own.
	return &provider{oidc: op, keys: oidc.NewRemoteKeySet(c.ctx(context.Background()), meta.JWKS), endSession: meta.EndSession, issParam: meta.IssParam}, nil
}

func (c *Client) oauth(p *provider) *oauth2.Config {
	return &oauth2.Config{ClientID: c.cfg.ClientID, ClientSecret: c.cfg.ClientSecret, Endpoint: p.oidc.Endpoint(),
		RedirectURL: c.cfg.AppURL + CallbackPath, Scopes: scopes}
}

// SignOutURL is where to send the browser once the app ended its own session: the provider's end_session_endpoint
// with the session's ID token, which ends the provider's session too and comes back to AppURL+"/". It is "" when
// there is no ID token or the provider has no such endpoint: the app's sign-out is then all there is.
func (c *Client) SignOutURL(ctx context.Context, idToken string) (string, error) {
	if idToken == "" {
		return "", nil
	}
	p, err := c.provider(ctx)
	if err != nil || p.endSession == "" {
		return "", err
	}
	u, err := url.Parse(p.endSession)
	if err != nil {
		return "", fmt.Errorf("%w: end_session_endpoint: %w", ErrUnavailable, err)
	}
	q := u.Query()
	q.Set("id_token_hint", idToken)
	q.Set("client_id", c.cfg.ClientID)
	q.Set("post_logout_redirect_uri", c.cfg.AppURL+"/")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// admin is whether groups make the person an admin of the app.
func admin(groups []string, clientID string) bool {
	for _, g := range groups {
		if g == "admin" || g == clientID+":admin" {
			return true
		}
	}
	return false
}

// refused wraps ErrRefused with what went wrong, for the app's logs.
func refused(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}
