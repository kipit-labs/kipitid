package accountshttp

import (
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
)

// Proxies is how the app is reached through reverse proxies: Header is the one carrying the client's IP ("" for
// none: RemoteAddr is the client), read only from a peer in Trusted. HeaderSetting and TrustedSetting name the app's
// settings for them in the warnings (KIPITID_REAL_IP_HEADER).
type Proxies struct {
	Header                        string
	Trusted                       []netip.Prefix
	HeaderSetting, TrustedSetting string
}

// RealIP sets RemoteAddr to the client IP a trusted reverse proxy reports in p.Header, so the limiters, sessions and
// audit log see the real client. The header is only read when the connection comes from one of p.Trusted, so
// clients cannot pick their own IP. For X-Forwarded-For, the address taken is the rightmost one that is not itself a
// trusted proxy. Without a header, RemoteAddr stays the socket address, and log warns once if requests look proxied.
// A trusted range covering the internet is warned about at once. A peer that isn't an IP (a Unix socket) is never
// trusted, and Protect fails its requests closed: an app behind a proxy on a Unix socket reaches it over TCP instead
// (the proxy on loopback, in Trusted, sending Header).
func RealIP(p Proxies, log *slog.Logger) func(http.Handler) http.Handler {
	header := http.CanonicalHeaderKey(p.Header)
	for _, t := range p.Trusted {
		if t.Addr().Is4() && t.Bits() < 8 || !t.Addr().Is4() && t.Bits() < 16 {
			log.Warn(p.TrustedSetting+" has a very wide range: any client in it can choose the IP it is counted as",
				"range", t)
		}
	}
	return func(next http.Handler) http.Handler {
		if header == "" {
			var once sync.Once
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
					once.Do(func() {
						log.Warn("requests come through a proxy but " + p.HeaderSetting + " is unset: every client counts " +
							"as the proxy's IP in the sign-in limits, sessions and audit log")
					})
				}
				next.ServeHTTP(w, r)
			})
		}
		isTrusted := func(a netip.Addr) bool {
			a = a.Unmap()
			for _, t := range p.Trusted {
				if t.Contains(a) {
					return true
				}
			}
			return false
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if peer, err := netip.ParseAddrPort(r.RemoteAddr); err == nil && isTrusted(peer.Addr()) {
				if ip, ok := headerIP(r.Header.Values(header), header == "X-Forwarded-For", isTrusted); ok {
					r.RemoteAddr = ip.String()
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// headerIP reads the client IP from a header's values. A list header is walked from the right, past the trusted
// proxies that appended to it.
func headerIP(values []string, list bool, trusted func(netip.Addr) bool) (netip.Addr, bool) {
	if !list {
		if len(values) != 1 {
			return netip.Addr{}, false
		}
		a, err := netip.ParseAddr(strings.TrimSpace(values[0]))
		return a.Unmap(), err == nil
	}
	var hops []string
	for _, v := range values {
		hops = append(hops, strings.Split(v, ",")...)
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			return netip.Addr{}, false
		}
		if !trusted(a) {
			return a.Unmap(), true
		}
	}
	return netip.Addr{}, false
}
