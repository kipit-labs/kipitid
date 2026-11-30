package http

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

const (
	sessionCookie = "kipitid_session"
	// deviceCookie marks a browser its user signed in on (auth.DeviceToken); it outlives sign-out.
	deviceCookie = "kipitid_device"
	// mfaCookie names the sign-in waiting for its second factor (auth.SecondStep): this browser's alone.
	mfaCookie = "kipitid_mfa"
)

// publicRoutes are reachable without a session.
var publicRoutes = map[string]bool{
	"GET /api/health":                    true,
	"GET /api/auth/state":                true,
	"GET /api/branding/logo":             true, // the sign-in pages show it
	"POST /api/auth/setup":               true,
	"POST /api/auth/login":               true,
	"POST /api/auth/register":            true,
	"POST /api/auth/register/verify":     true, // the link's token is the credential
	"POST /api/auth/logout":              true,
	"POST /api/auth/password/forgot":     true,
	"POST /api/auth/password/reset":      true, // the reset token is the credential
	"POST /api/auth/recover":             true, // the reset token, the passkey and a second factor's code
	"POST /api/auth/recover/options":     true,
	"POST /api/invites/preview":          true, // the invite token is the credential
	"POST /api/invites/accept":           true, // the invite token is the credential
	"POST /api/auth/mfa":                 true, // the pending sign-in's cookie and the second factor are the credentials
	"POST /api/auth/mfa/options":         true,
	"POST /api/auth/passkey":             true, // the passkey is the credential
	"POST /api/auth/passkey/options":     true,
	"POST /api/auth/new-account/options": true, // a passkey for an account the next request makes, which checks its token
	// The provider's sign-in is the credential, the invite token for an invite.
	"POST /api/auth/external/{id}/start":  true,
	"POST /api/auth/external/{id}/invite": true,
	"GET " + auth.ExternalCallbackPath:    true, // the flow's cookie and the provider's code
}

type signedInKey struct{}

// signedIn is who protect found on the request, and the session they came with.
type signedIn struct {
	user    domain.User
	session domain.Session
}

func current(r *http.Request) signedIn {
	s, _ := r.Context().Value(signedInKey{}).(signedIn)
	return s
}

// user is the signed-in user protect put on the request.
func user(r *http.Request) domain.User { return current(r).user }

// protect refuses cross-origin mutations, records the client on the request, and requires a session on every
// route but publicRoutes. Nothing under /api is cached: it is all someone's account.
func (a *API) protect(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !sameOrigin(r) {
			writeError(w, http.StatusForbidden, "cross_origin", "cross-origin request refused", nil)
			return
		}
		r = r.WithContext(domain.WithClient(r.Context(), domain.Client{UserAgent: r.UserAgent(), IP: clientIP(r)}))
		_, pattern := mux.Handler(r)
		if publicRoutes[pattern] {
			mux.ServeHTTP(w, r)
			return
		}
		u, sess, err := a.auth.Authenticate(r.Context(), a.sessionToken(r))
		if err == nil && strings.Contains(pattern, " /api/admin/") {
			err = a.auth.AdminAccess(u, sess)
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), signedInKey{}, signedIn{u, sess})))
	})
}

// sameOrigin rejects state-changing requests from another origin. SameSite=Lax keeps the cookie off cross-site
// posts, but a sibling app (trek.example.com next to id.example.com) is same-site: the Origin must be this host
// exactly, and browsers that say where a request comes from (Sec-Fetch-Site) must say same-origin.
func sameOrigin(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser client
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func (a *API) sessionToken(r *http.Request) string { return a.cookie(r, sessionCookie) }

// SessionToken is the browser's session cookie, for the OpenID Connect routes outside the API.
func (a *API) SessionToken(r *http.Request) string { return a.sessionToken(r) }

// cookieName is name with the __Host- prefix over HTTPS: the browser then keeps the cookie to this host, Secure, on
// every path, so a sibling subdomain can't plant one (a session of the attacker's, or a forged device).
func (a *API) cookieName(name string) string {
	if a.cfg.CookieSecure {
		return "__Host-" + name
	}
	return name
}

func (a *API) cookie(r *http.Request, name string) string {
	c, err := r.Cookie(a.cookieName(name))
	if err != nil {
		return ""
	}
	return c.Value
}

// setSessionCookie is HttpOnly (scripts never see it), Secure behind HTTPS, and SameSite=Lax: sent when an app
// sends the browser here, never on another site's requests.
func (a *API) setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	a.setCookie(w, sessionCookie, token, maxAge)
}

func (a *API) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName(name),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   a.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

// limited runs a credential check under the per-IP failure limiter: check returns the user signed in and the session
// token to set, and its failures count against the IP. The browser becomes one of the user's known devices. A right
// password on an account with a second factor answers 202 {mfa: methods} instead, the pending sign-in in a cookie.
func (a *API) limited(w http.ResponseWriter, r *http.Request, body any, check func() (domain.User, string, error)) {
	a.limitedCodes(w, r, body, func() (domain.User, string, []string, error) {
		u, token, err := check()
		return u, token, nil, err
	}, http.StatusOK)
}

// signedInBody is a sign-in's answer: the user, and the recovery codes a passkey just made brought, shown this once.
type signedInBody struct {
	domain.User
	RecoveryCodes []string `json:"recoveryCodes,omitempty"`
}

// limitedCodes is limited for a check that may bring recovery codes.
func (a *API) limitedCodes(w http.ResponseWriter, r *http.Request, body any, check func() (domain.User, string, []string, error), status int) {
	ip := clientNet(r)
	if !a.limiter.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	if !decode(w, r, body) {
		return
	}
	v, token, codes, err := check()
	var step *auth.SecondStep
	if errors.As(err, &step) {
		a.limiter.pass(r.Context(), ip)
		a.setCookie(w, mfaCookie, step.Token, int(auth.SecondStepTTL.Seconds()))
		writeJSON(w, http.StatusAccepted, struct {
			MFA []string `json:"mfa"`
		}{step.Methods})
		return
	}
	if err != nil {
		a.limiter.fail(r.Context(), ip)
		a.fail(w, err)
		return
	}
	a.signIn(w, r, ip, v.ID, token, status, signedInBody{v, codes})
}

// signIn ends a credential check that passed for userID: its new session's cookie, the device's, and body.
func (a *API) signIn(w http.ResponseWriter, r *http.Request, ip, userID, token string, status int, body any) {
	a.limiter.pass(r.Context(), ip)
	if a.cookie(r, mfaCookie) != "" {
		a.setCookie(w, mfaCookie, "", -1)
	}
	a.setSessionCookie(w, token, int(auth.SessionTTL.Seconds()))
	a.setCookie(w, deviceCookie, a.auth.DeviceToken(userID), int(auth.DeviceTTL.Seconds()))
	writeJSON(w, status, body)
}

// checked runs check, which needs the user's password or second factor, under the per-IP failure limiter: a wrong one
// counts.
func (a *API) checked(w http.ResponseWriter, r *http.Request, body any, check func() error) bool {
	ip := clientNet(r)
	if !a.limiter.allow(r.Context(), ip) {
		tooMany(w)
		return false
	}
	if !decode(w, r, body) {
		return false
	}
	if err := check(); err != nil {
		if errors.Is(err, auth.ErrWrongPassword) || errors.Is(err, auth.ErrWrongCode) || errors.Is(err, auth.ErrCodeUsed) ||
			errors.Is(err, auth.ErrPasskeyRefused) {
			a.limiter.fail(r.Context(), ip)
		}
		a.fail(w, err)
		return false
	}
	a.limiter.pass(r.Context(), ip)
	return true
}

func tooMany(w http.ResponseWriter) {
	writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many attempts, try again later", nil)
}

// clientNet is the network the client's failures count against (domain.NetOf).
func clientNet(r *http.Request) string { return domain.NetOf(clientIP(r)) }

// clientIP is the client's address; RealIP already replaced RemoteAddr with the client's when a
// trusted proxy sent the request.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
