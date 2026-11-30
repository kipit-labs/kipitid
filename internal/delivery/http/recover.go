package http

import (
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// recoverOptions starts adding a passkey with a reset link, each start counting against the IP as a ceremony does.
func (a *API) recoverOptions(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !a.ceremonies.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	a.ceremonies.fail(r.Context(), ip)
	var b struct {
		Token string `json:"token"`
	}
	if decode(w, r, &b) {
		st, err := a.auth.RecoverOptions(r.Context(), b.Token)
		reply(a, w, http.StatusOK, st, err)
	}
}

// recoverWithPasskey adds the passkey with the reset link and signs in with it; a failure counts against the IP as a
// wrong password does. The recovery codes it brought are shown this once.
func (a *API) recoverWithPasskey(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !a.limiter.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	var b struct {
		passkeyAnswer
		Token string `json:"token"`
		Code  string `json:"code"`
		Name  string `json:"name"`
	}
	if !decode(w, r, &b) {
		return
	}
	u, token, added, err := a.auth.RecoverWithPasskey(r.Context(), b.Token, b.Code, b.Ceremony, b.Name, b.Credential)
	if err != nil {
		a.limiter.fail(r.Context(), ip)
		a.fail(w, err)
		return
	}
	a.signIn(w, r, ip, u.ID, token, http.StatusOK, struct {
		User          domain.User `json:"user"`
		RecoveryCodes []string    `json:"recoveryCodes,omitempty"`
	}{u, added.RecoveryCodes})
}
