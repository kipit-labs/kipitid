// Package oidc serves kipitid as an OpenID Connect provider, with zitadel's op doing the protocol: the authorization
// code flow with PKCE for the configured apps, discovery, keys, userinfo and sign-out. The only package importing op.
package oidc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"github.com/zitadel/oidc/v3/pkg/op"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

const (
	authorizePath  = "/oidc/authorize"
	loginPath      = "/oidc/login"
	tokenPath      = "/oidc/token"
	revokePath     = "/oidc/revoke"
	userinfoPath   = "/oidc/userinfo"
	endSessionPath = "/oidc/end_session"
	keysPath       = "/oidc/keys"
	consentPath    = "/oidc/consent"
	// signInPath is the web app's sign-in, which comes back to loginPath once signed in.
	signInPath = "/?authRequest="
	// consentScreenPath is the web app's consent screen, which posts to consentPath and comes back to loginPath.
	consentScreenPath = "/consent?authRequest="
	// secondFactorPath is the web app's page asking an app's sign-in for a second factor (or one set up first), which
	// comes back to loginPath.
	secondFactorPath = "/second-factor?authRequest="
	// noAccessPath is the web app's page for a restricted app's sign-in refused: the person learns why, the app nothing.
	noAccessPath = "/no-access?authRequest="
	// confirmSignOutPath is the web app's page asking whether to sign out, which comes back to endSessionPath.
	confirmSignOutPath = "/sign-out"
	// maxBody caps a request's body: a token request's form is well under 1 KB.
	maxBody = 64 << 10
	// authorizeLimit is how many sign-in requests an address makes in authorizeWindow: a person signs in to a few apps.
	authorizeLimit  = 60
	authorizeWindow = 10 * time.Minute
	// tokenLimit is how many failed client authentications an address makes in tokenWindow: a working app makes none.
	tokenLimit  = 30
	tokenWindow = 10 * time.Minute
)

// Options are what the provider needs from the rest of kipitid.
type Options struct {
	// Issuer is kipitid's public URL (KIPITID_APP_URL).
	Issuer string
	// SessionToken reads the browser's kipitid session cookie.
	SessionToken func(*http.Request) string
	// SecureCookies marks the browser cookie Secure, with the __Host- prefix (KIPITID_COOKIE_SECURE).
	SecureCookies bool
	Log           *slog.Logger
}

type handler struct {
	op         *op.Provider
	storage    *storage
	opts       Options
	mux        *http.ServeMux
	authorizes accountshttp.Limiter
	tokens     accountshttp.Limiter
}

// New serves discovery at /.well-known/openid-configuration and the protocol under /oidc/.
func New(svc *provider.Service, authSvc *auth.Service, opts Options) (http.Handler, error) {
	opts.Issuer = strings.TrimRight(opts.Issuer, "/")
	st := &storage{svc: svc, auth: authSvc}
	var key [32]byte
	_, _ = rand.Read(key[:]) // encrypts the codes, which live a minute: a restart may forget it
	config := &op.Config{CryptoKey: key, DefaultLogoutRedirectURI: opts.Issuer + "/", CodeMethodS256: true,
		AuthMethodPost: true, GrantTypeRefreshToken: true, SupportedScopes: []string{zoidc.ScopeOpenID, zoidc.ScopeProfile, zoidc.ScopeEmail,
			provider.ScopeGroups, provider.ScopeKipit, provider.ScopeOfflineAccess},
		SupportedClaims: []string{"sub", "aud", "exp", "iat", "iss", "auth_time", "nonce", "amr", "azp", "at_hash", "c_hash",
			"sid", "name", "preferred_username", "locale", "email", "email_verified", "groups", "kipitid_unit"}}
	options := []op.Option{
		op.WithCustomEndpoints(op.NewEndpoint(authorizePath), op.NewEndpoint(tokenPath), op.NewEndpoint(userinfoPath),
			op.NewEndpoint(revokePath), op.NewEndpoint(endSessionPath), op.NewEndpoint(keysPath)),
		op.WithIDTokenHintKeySet(&op.OpenIDKeySet{Storage: hintKeys{st}}),
		op.WithCORSOptions(nil), // apps call from their servers; no browser script needs these routes
	}
	if strings.HasPrefix(opts.Issuer, "http://") {
		options = append(options, op.WithAllowInsecure())
	}
	p, err := op.NewProvider(config, st, op.StaticIssuer(opts.Issuer), options...)
	if err != nil {
		return nil, err
	}
	h := &handler{op: p, storage: st, opts: opts, mux: http.NewServeMux(),
		authorizes: accountshttp.NewLimiter(authorizeLimit, authorizeWindow), tokens: accountshttp.NewLimiter(tokenLimit, tokenWindow)}
	h.mux.HandleFunc("GET /.well-known/openid-configuration", h.discovery)
	h.mux.Handle(authorizePath, withIss(http.HandlerFunc(h.authorize), opts.Issuer))
	h.mux.Handle("GET "+loginPath, withIss(http.HandlerFunc(h.login), opts.Issuer))
	h.mux.HandleFunc("GET "+consentPath, h.consentScreen)
	h.mux.HandleFunc("POST "+consentPath, h.consent)
	h.mux.HandleFunc("POST "+tokenPath, h.token)
	h.mux.HandleFunc("POST "+revokePath, h.revoke)
	h.mux.HandleFunc(userinfoPath, h.userinfo)
	h.mux.HandleFunc(endSessionPath, h.endSession)
	h.mux.Handle("GET "+keysPath, p)
	return h, nil
}

// ServeHTTP records the client on the request, as the API does, and keeps every answer out of caches.
func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	h.mux.ServeHTTP(w, r.WithContext(domain.WithClient(r.Context(), domain.Client{UserAgent: r.UserAgent(), IP: ip})))
}

// discovery is op's, saying what kipitid does and no more: the code flow, PKCE S256, the issuer in the
// authorization response (RFC 9207); and, with a kipit app among the clients, the kipit scope and
// kipitid_changes_endpoint, the apps' sync, by which an app tells a kipit world from another provider; always
// kipitid_connect_endpoint, where a kipit app connects itself.
func (h *handler) discovery(w http.ResponseWriter, r *http.Request) {
	c := op.CreateDiscoveryConfig(op.ContextWithIssuer(r.Context(), h.opts.Issuer), h.op, h.storage)
	c.ResponseTypesSupported = []string{string(zoidc.ResponseTypeCode)}
	c.ResponseModesSupported = []string{string(zoidc.ResponseModeQuery)}
	c.GrantTypesSupported = []zoidc.GrantType{zoidc.GrantTypeCode, zoidc.GrantTypeRefreshToken}
	c.CodeChallengeMethodsSupported = []zoidc.CodeChallengeMethod{zoidc.CodeChallengeMethodS256}
	c.IntrospectionEndpoint, c.DeviceAuthorizationEndpoint, c.CheckSessionIframe = "", "", ""
	c.IntrospectionEndpointAuthMethodsSupported = nil
	raw, _ := json.Marshal(c)
	var doc map[string]any
	_ = json.Unmarshal(raw, &doc)
	doc["authorization_response_iss_parameter_supported"] = true
	// Where a kipit app sends its admin to connect it (/connect, then POST /api/connect/token): an app tells a
	// kipitid that connects apps from an older one or another provider by it.
	doc["kipitid_connect_endpoint"] = h.opts.Issuer + "/connect"
	if h.storage.svc.World() {
		doc["kipitid_changes_endpoint"] = h.opts.Issuer + "/api/v1/changes"
	} else {
		doc["scopes_supported"] = slices.DeleteFunc(slices.Clone(c.ScopesSupported), func(s string) bool { return s == provider.ScopeKipit })
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(doc)
}

// login is where op sends the browser for request id: signed in, the request completes and the browser goes back
// to the app with its code, in this same response, so only the browser that signed in ever holds the code.
// Signed out, or signed in too long ago for the app (prompt=login, max_age), it goes to the web app's sign-in, which
// comes back here; unless the app said prompt=none, which it hears as login_required. An app not yet granted what it
// asks goes through the consent screen the same way, or hears consent_required.
func (h *handler) login(w http.ResponseWriter, r *http.Request) {
	ctx, id, browser := r.Context(), r.URL.Query().Get("id"), h.browser(r)
	req, err := h.storage.svc.AuthRequest(ctx, id, browser)
	if err != nil {
		h.fail(w, err)
		return
	}
	r = r.WithContext(op.ContextWithIssuer(ctx, h.opts.Issuer))
	u, sess, err := h.storage.auth.Authenticate(ctx, h.opts.SessionToken(r))
	signedOut := errors.Is(err, auth.ErrSignedOut)
	done := req
	if err == nil {
		done, err = h.storage.svc.Complete(ctx, id, browser, u, sess)
	}
	switch {
	case (signedOut || errors.Is(err, provider.ErrSignInAgain)) && req.PromptNone:
		op.AuthRequestError(w, r, authRequest{req}, zoidc.ErrLoginRequired(), h.op)
	case errors.Is(err, provider.ErrConsentRequired) && req.PromptNone:
		op.AuthRequestError(w, r, authRequest{req}, &zoidc.Error{ErrorType: "consent_required", Description: "the person has not granted this app what it asks"}, h.op)
	case errors.Is(err, provider.ErrConsentRequired):
		http.Redirect(w, r, consentScreenPath+url.QueryEscape(id), http.StatusFound)
	case errors.Is(err, provider.ErrMFARequired) && req.PromptNone:
		op.AuthRequestError(w, r, authRequest{req}, zoidc.ErrInteractionRequired().WithDescription("this app takes only sign-ins with a second factor"), h.op)
	case errors.Is(err, provider.ErrMFARequired):
		http.Redirect(w, r, secondFactorPath+url.QueryEscape(id), http.StatusFound)
	case errors.Is(err, provider.ErrRestricted) && req.PromptNone: // no page may show
		op.AuthRequestError(w, r, authRequest{req}, zoidc.ErrAccessDenied().WithDescription("this account may not sign in to this app"), h.op)
	case errors.Is(err, provider.ErrRestricted):
		http.Redirect(w, r, noAccessPath+url.QueryEscape(id), http.StatusFound)
	case signedOut:
		http.Redirect(w, r, signInPath+url.QueryEscape(id), http.StatusFound)
	case errors.Is(err, provider.ErrSignInAgain): // the web app shows its sign-in to the signed in too
		http.Redirect(w, r, signInPath+url.QueryEscape(id)+"&login=1", http.StatusFound)
	case err != nil:
		h.fail(w, err)
	default:
		op.AuthResponse(authRequest{done}, h.op, w, r)
	}
}

// consentScreen is what the web app's consent screen shows of request id, in JSON, to the signed-in browser that
// made it.
func (h *handler) consentScreen(w http.ResponseWriter, r *http.Request) {
	if _, _, err := h.storage.auth.Authenticate(r.Context(), h.opts.SessionToken(r)); err != nil {
		h.signedOut(w, err)
		return
	}
	screen, err := h.storage.svc.ConsentScreen(r.Context(), r.URL.Query().Get("id"), h.browser(r))
	if err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(screen)
}

// consent is the consent screen's answer for request id, from kipitid's own page only (as the sign-out's
// confirmation): allowed, the grant is recorded and the browser goes back to loginPath for its code; denied
// (deny=1), to the app with access_denied. Where to go comes back in JSON.
func (h *handler) consent(w http.ResponseWriter, r *http.Request) {
	if origin, err := url.Parse(r.Header.Get("Origin")); err != nil || origin.Host != r.Host {
		http.Error(w, "answer from kipitid's own page", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "unreadable form", http.StatusBadRequest)
		return
	}
	ctx, id, browser := r.Context(), r.PostForm.Get("id"), h.browser(r)
	u, _, err := h.storage.auth.Authenticate(ctx, h.opts.SessionToken(r))
	if err != nil {
		h.signedOut(w, err)
		return
	}
	if r.PostForm.Get("deny") == "1" {
		req, err := h.storage.svc.AuthRequest(ctx, id, browser)
		if err != nil {
			h.fail(w, err)
			return
		}
		_ = h.storage.svc.DeleteAuthRequest(ctx, id) // its expiry would delete it too
		op.AuthRequestError(&issWriter{ResponseWriter: &jsonRedirect{ResponseWriter: w}, issuer: h.opts.Issuer},
			r.WithContext(op.ContextWithIssuer(ctx, h.opts.Issuer)), authRequest{req}, zoidc.ErrAccessDenied(), h.op)
		return
	}
	if err := h.storage.svc.Consent(ctx, id, browser, u); err != nil {
		h.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{"redirect": loginPath + "?id=" + url.QueryEscape(id)})
}

func (h *handler) signedOut(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrSignedOut) {
		http.Error(w, "signed out", http.StatusUnauthorized)
		return
	}
	h.fail(w, err)
}

func (h *handler) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, provider.ErrRequestGone) {
		http.Error(w, "This sign-in request is unknown, used or expired: go back to the app and sign in again.", http.StatusBadRequest)
		return
	}
	h.opts.Log.Error("oidc sign-in", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}

// token is op's token endpoint, under the per-IP failure limiter, with every refusal of an app's request in the
// audit log: a wrong secret, code or verifier is either a broken app or someone trying. Only a failed client
// authentication counts against the address: an app that proved itself with its secret redeems the codes browsers
// bring it, and bogus ones made to block its address mustn't stop its real sign-ins.
func (h *handler) token(w http.ResponseWriter, r *http.Request) {
	if !h.tokens.Allow(r) {
		oauthError(w, http.StatusTooManyRequests, "invalid_request", "too many refused requests from this address, try again later")
		return
	}
	if err := r.ParseForm(); err != nil { // op reads the same form
		h.tokens.Fail(r)
		oauthError(w, http.StatusBadRequest, "invalid_request", "unreadable form")
		return
	}
	rec := &recorder{ResponseWriter: w}
	// The other grants op knows (JWT profile, token exchange...) never reach it: kipitid has nothing behind them.
	if g := r.PostForm.Get("grant_type"); g != "" && g != string(zoidc.GrantTypeCode) && g != string(zoidc.GrantTypeRefreshToken) {
		oauthError(rec, http.StatusBadRequest, "unsupported_grant_type", "only authorization_code and refresh_token are supported")
	} else {
		h.op.ServeHTTP(rec, r)
	}
	if rec.status < 400 {
		h.tokens.Pass(r)
		return
	}
	var e struct{ Error string }
	_ = json.Unmarshal(rec.body.Bytes(), &e)
	id, secret, ok := r.BasicAuth()
	if ok { // RFC 6749 form-encodes the basic credentials
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
	} else {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	// op checks the code before the secret, so its error doesn't say whether the app proved itself.
	if h.storage.svc.CheckSecret(r.Context(), id, secret) != nil {
		h.tokens.Fail(r)
	}
	if _, err := h.storage.svc.Client(r.Context(), id); err == nil { // made-up ids would fill the log with anything
		h.storage.svc.TokenRefused(r.Context(), id, e.Error)
	}
}

func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}

// userinfo is op's, refusing an access token in the URL (RFC 6750 2.3), where logs and Referer headers keep it.
func (h *handler) userinfo(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Has("access_token") {
		oauthError(w, http.StatusBadRequest, "invalid_request", "send the access token in the Authorization header")
		return
	}
	h.op.ServeHTTP(w, r)
}

type sessionKey struct{}

type browserKey struct{}

// browserCookie holds a random value naming the browser, so a sign-in request is completed only by the browser
// that made it: someone else's, opening its link, would sign its user in to the attacker's request.
const browserCookie = "kipitid_oidc"

// authorize is op's authorize endpoint, with the browser's value at hand for the storage, set in its cookie first.
// Each request counts against the address: each is a row kept for AuthRequestTTL.
func (h *handler) authorize(w http.ResponseWriter, r *http.Request) {
	if !h.authorizes.Allow(r) {
		http.Error(w, "Too many sign-in requests from this address: try again in a few minutes.", http.StatusTooManyRequests)
		return
	}
	h.authorizes.Fail(r)
	browser := h.browser(r)
	if len(browser) != 43 { // other tabs' requests keep the value they were made with
		var b [32]byte
		_, _ = rand.Read(b[:])
		browser = base64.RawURLEncoding.EncodeToString(b[:])
	}
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(), Value: browser, Path: "/", MaxAge: int(provider.AuthRequestTTL.Seconds()),
		HttpOnly: true, Secure: h.opts.SecureCookies, SameSite: http.SameSiteLaxMode})
	h.op.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), browserKey{}, browser)))
}

func (h *handler) browser(r *http.Request) string {
	c, err := r.Cookie(h.cookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

// cookieName has the __Host- prefix over HTTPS, as the session's: a sibling subdomain can't plant it.
func (h *handler) cookieName() string {
	if h.opts.SecureCookies {
		return "__Host-" + browserCookie
	}
	return browserCookie
}

type confirmedKey struct{}

type queryKey struct{}

// endSession is op's end_session endpoint, with the browser's session token and the request at hand for the
// storage. The web app's confirmation posts the request back with confirm=1, from kipitid's own page only, and gets
// where to go in JSON: a form posted to another site's page would be blocked by form-action 'self'.
func (h *handler) endSession(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "unreadable form", http.StatusBadRequest)
		return
	}
	form := maps.Clone(r.Form)
	form.Del("confirm")
	ctx := context.WithValue(context.WithValue(r.Context(), sessionKey{}, h.opts.SessionToken(r)), queryKey{}, form.Encode())
	if r.Method == http.MethodPost && r.PostForm.Get("confirm") == "1" {
		if origin, err := url.Parse(r.Header.Get("Origin")); err != nil || origin.Host != r.Host {
			http.Error(w, "confirm from kipitid's own page", http.StatusForbidden)
			return
		}
		h.op.ServeHTTP(&jsonRedirect{ResponseWriter: w}, r.WithContext(context.WithValue(ctx, confirmedKey{}, true)))
		return
	}
	h.op.ServeHTTP(w, r.WithContext(ctx))
}

// jsonRedirect turns op's redirect into {"redirect": location}, for a script to follow.
type jsonRedirect struct{ http.ResponseWriter }

func (w *jsonRedirect) WriteHeader(code int) {
	if code != http.StatusFound {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	h := w.Header()
	loc := h.Get("Location")
	h.Del("Location")
	h.Set("Content-Type", "application/json")
	w.ResponseWriter.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w.ResponseWriter).Encode(map[string]string{"redirect": loc})
}

// recorder keeps the status and the start of an error body.
type recorder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	if r.status >= 400 && r.body.Len() < 1024 {
		r.body.Write(b)
	}
	return r.ResponseWriter.Write(b)
}

// withIss adds the issuer to every authorization response, success or error (RFC 9207), so an app talking to
// several providers can't be sent another's code.
func withIss(next http.Handler, issuer string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&issWriter{ResponseWriter: w, issuer: issuer}, r)
	})
}

type issWriter struct {
	http.ResponseWriter
	issuer string
}

func (w *issWriter) WriteHeader(code int) {
	if code == http.StatusFound || code == http.StatusSeeOther {
		if loc, err := url.Parse(w.Header().Get("Location")); err == nil {
			if q := loc.Query(); q.Has("code") || q.Has("error") {
				q.Set("iss", w.issuer)
				loc.RawQuery = q.Encode()
				w.Header().Set("Location", loc.String())
			}
		}
	}
	w.ResponseWriter.WriteHeader(code)
}
