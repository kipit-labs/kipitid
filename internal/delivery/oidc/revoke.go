package oidc

import "net/http"

// revoke is op's revocation endpoint (RFC 7009), for an app to end a refresh token's family when its user signs
// out of it. It checks the app's secret as the token endpoint does, so it shares that endpoint's per-IP failure
// limiter.
func (h *handler) revoke(w http.ResponseWriter, r *http.Request) {
	if !h.tokens.Allow(r) {
		oauthError(w, http.StatusTooManyRequests, "invalid_request", "too many refused requests from this address, try again later")
		return
	}
	rec := &recorder{ResponseWriter: w}
	h.op.ServeHTTP(rec, r)
	if rec.status >= 400 {
		h.tokens.Fail(r)
		return
	}
	h.tokens.Pass(r)
}
