package accountshttp

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/kipit-labs/kipitid/accounts"
)

// Protect serves mux, this package's routes and the app's own alike: it refuses cross-origin mutations, records the
// client on the request (accounts.WithClient), and requires a session on every route but the public ones (Public,
// Options.Public), and on /api/admin and under it an admin past their second factor, checked before anything else.
// Nothing is cached: it is all someone's account. A route no one registered is the session check's too, so signed out
// it answers signed_out, never which routes exist. A request whose peer isn't an IP (a Unix socket) has no client: it
// fails closed, every route alike, so no limiter counts everyone as one network. With Options.Pass, a pass stands in for
// the session where TakesPass says so.
func (s *Server[U]) Protect(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !sameOrigin(r) {
			s.fail(w, r, ErrCrossOrigin)
			return
		}
		ip := clientIP(r)
		if ip == "" {
			s.fail(w, r, accounts.ErrNoClient)
			return
		}
		r = r.WithContext(accounts.WithClient(r.Context(), accounts.Client{UserAgent: r.UserAgent(), IP: ip}))
		_, pattern := mux.Handler(r)
		if s.public[pattern] {
			mux.ServeHTTP(w, r)
			return
		}
		u, sess, err := s.authenticate(r, pattern)
		if err == nil && admin(pattern) {
			err = s.svc.AdminAccess(u, sess)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), signedInKey{}, signedIn[U]{u, sess})))
	})
}

// passRoutes are this package's routes a pass opens: who the person is, and what they set in the app itself. How they sign
// in, their sessions and agents, leaving and the admin's pages take a session.
var passRoutes = map[string]bool{"GET /api/me": true, "PATCH /api/me": true}

// TakesPass is whether a pass opens the route of pattern, as it is registered: every one of the app's own but those of
// Options.NoPass, the admin's and the public ones, which see nobody. The app's tests list them.
func (s *Server[U]) TakesPass(pattern string) bool {
	return s.o.Pass != nil && pattern != "" && !s.noPass[pattern] && !s.public[pattern] && !admin(pattern)
}

// authenticate is who asks: a session's, or without one a pass's.
func (s *Server[U]) authenticate(r *http.Request, pattern string) (U, accounts.Session, error) {
	session := s.SessionToken(r)
	scheme, pass, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if session != "" || !strings.EqualFold(scheme, "Bearer") || s.o.Pass == nil {
		return s.svc.Authenticate(r.Context(), session)
	}
	var none U
	id, err := s.o.Pass(r.Context(), pass)
	if err != nil {
		return none, accounts.Session{}, err
	}
	if !s.TakesPass(pattern) {
		return none, accounts.Session{}, ErrNoPass
	}
	return s.svc.AuthenticatePass(r.Context(), id)
}

// admin is whether a route pattern ("[METHOD ][HOST]/PATH") is /api/admin or under it, however the app registered it.
func admin(pattern string) bool {
	_, path, ok := strings.Cut(pattern, "/")
	path = "/" + path
	return ok && (path == "/api/admin" || strings.HasPrefix(path, "/api/admin/"))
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

// clientNet is the network the client's failures count against (accounts.NetOf).
func clientNet(r *http.Request) string { return accounts.NetOf(clientIP(r)) }

// clientIP is the client's address; RealIP already replaced RemoteAddr with the client's when a trusted proxy sent
// the request. "" when it isn't an IP.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return ""
	}
	return ip.String()
}

const (
	sessionCookie = "_session"
	// deviceCookie marks a browser its user signed in on (DeviceToken); it outlives sign-out.
	deviceCookie = "_device"
	// mfaCookie names the sign-in waiting for its second factor (accounts.SecondStep): this browser's alone.
	mfaCookie = "_mfa"
	// externalCookie binds a sign-in at an outside provider to the browser that started it: it holds the flow's state.
	externalCookie = "_external"
	// externalTTL is how long the browser has at the provider (the flow's own lifetime).
	externalTTL = 10 * 60
)

// SessionToken is the browser's session cookie, for the app's routes outside Protect (kipitid's OpenID Connect).
func (s *Server[U]) SessionToken(r *http.Request) string { return s.cookie(r, sessionCookie) }

// cookieName is the cookie's name, with the __Host- prefix over HTTPS: the browser then keeps the cookie to this host,
// Secure, on every path, so a sibling subdomain can't plant one (a session of the attacker's, or a forged device).
func (s *Server[U]) cookieName(suffix string) string {
	if s.o.Secure {
		return "__Host-" + s.o.Cookie + suffix
	}
	return s.o.Cookie + suffix
}

func (s *Server[U]) cookie(r *http.Request, suffix string) string {
	c, err := r.Cookie(s.cookieName(suffix))
	if err != nil {
		return ""
	}
	return c.Value
}

// setCookie sets a cookie HttpOnly (scripts never see it), Secure behind HTTPS, and SameSite=Lax: sent when an app
// sends the browser here, never on another site's requests.
func (s *Server[U]) setCookie(w http.ResponseWriter, suffix, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.cookieName(suffix),
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.o.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}
