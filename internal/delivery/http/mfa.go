package http

import (
	"encoding/json"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// passkeyAnswer is the browser's answer to a passkey ceremony.
type passkeyAnswer struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

// finishSignIn passes the second factor of the sign-in this browser started with its password.
func (a *API) finishSignIn(w http.ResponseWriter, r *http.Request) {
	var p auth.Proof
	a.limited(w, r, &p, func() (domain.User, string, error) {
		p.Device = a.cookie(r, deviceCookie)
		return a.auth.FinishSignIn(r.Context(), a.cookie(r, mfaCookie), p)
	})
}

func (a *API) secondStepOptions(w http.ResponseWriter, r *http.Request) {
	a.ceremony(w, r, nil, func() (auth.Ceremony, error) { return a.auth.SecondStepOptions(r.Context(), a.cookie(r, mfaCookie)) })
}

func (a *API) passkeySignIn(w http.ResponseWriter, r *http.Request) {
	var b passkeyAnswer
	a.limited(w, r, &b, func() (domain.User, string, error) {
		return a.auth.PasskeySignIn(r.Context(), b.Ceremony, b.Credential)
	})
}

func (a *API) passkeySignInOptions(w http.ResponseWriter, r *http.Request) {
	a.ceremony(w, r, nil, a.auth.SignInOptions)
}

// newAccountOptions starts making the passkey of an account the next request makes (setup, sign-up, an invite).
func (a *API) newAccountOptions(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Label string `json:"label"`
		Name  string `json:"name"`
	}
	a.ceremony(w, r, &b, func() (auth.Ceremony, error) { return a.auth.NewAccountOptions(b.Label, b.Name) })
}

// ceremony starts a passkey ceremony, each start counting against the IP: the server keeps it until it ends. body
// is what the request carries ({} for nil).
func (a *API) ceremony(w http.ResponseWriter, r *http.Request, body any, start func() (auth.Ceremony, error)) {
	ip := clientNet(r)
	if !a.ceremonies.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	a.ceremonies.fail(r.Context(), ip)
	if body == nil {
		body = &struct{}{}
	}
	if decode(w, r, body) {
		c, err := start()
		reply(a, w, http.StatusOK, c, err)
	}
}

func (a *API) mfaState(w http.ResponseWriter, r *http.Request) {
	st, err := a.auth.MFAState(r.Context(), user(r))
	reply(a, w, http.StatusOK, st, err)
}

// stepUp passes a second factor again, as admin actions need one within minutes.
func (a *API) stepUp(w http.ResponseWriter, r *http.Request) {
	var p auth.Proof
	c := current(r)
	if a.checked(w, r, &p, func() error {
		p.Device = a.cookie(r, deviceCookie)
		return a.auth.StepUp(r.Context(), c.user, c.session, p)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) stepUpOptions(w http.ResponseWriter, r *http.Request) {
	a.ceremony(w, r, nil, func() (auth.Ceremony, error) { return a.auth.StepUpOptions(r.Context(), user(r)) })
}

type passwordBody struct {
	Password string `json:"password"`
}

func (a *API) beginTOTP(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	var setup auth.TOTPSetup
	if a.checked(w, r, &b, func() (err error) {
		c := current(r)
		setup, err = a.auth.BeginTOTP(r.Context(), c.user, c.session, b.Password)
		return err
	}) {
		writeJSON(w, http.StatusOK, setup)
	}
}

func (a *API) enableTOTP(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &b) {
		return
	}
	c := current(r)
	codes, err := a.auth.EnableTOTP(r.Context(), c.user, c.session, b.Code)
	reply(a, w, http.StatusOK, struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}{codes}, err)
}

func (a *API) disableTOTP(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	c := current(r)
	if a.checked(w, r, &b, func() error { return a.auth.DisableTOTP(r.Context(), c.user, c.session, b.Password, b.Code) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) passkeyOptions(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	var cer auth.Ceremony
	c := current(r)
	if a.checked(w, r, &b, func() (err error) {
		cer, err = a.auth.PasskeyOptions(r.Context(), c.user, c.session, b.Password)
		return err
	}) {
		writeJSON(w, http.StatusOK, cer)
	}
}

func (a *API) addPasskey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		passkeyAnswer
		Name string `json:"name"`
	}
	if !decode(w, r, &b) {
		return
	}
	c := current(r)
	p, err := a.auth.AddPasskey(r.Context(), c.user, c.session, b.Ceremony, b.Name, b.Credential)
	reply(a, w, http.StatusCreated, p, err)
}

func (a *API) renamePasskey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if decode(w, r, &b) {
		c := current(r)
		noContent(a, w, a.auth.RenamePasskey(r.Context(), c.user, c.session, r.PathValue("id"), b.Name))
	}
}

func (a *API) deletePasskey(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	c := current(r)
	if a.checked(w, r, &b, func() error {
		return a.auth.DeletePasskey(r.Context(), c.user, c.session, r.PathValue("id"), b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
