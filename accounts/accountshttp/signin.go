package accountshttp

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// limited runs a credential check under the per-network failure limiter: check returns the user signed in and the
// session token to set, and its failures count against the network. The browser becomes one of the user's known
// devices. A right password on an account with a second factor answers 202 {mfa: methods} instead, the pending
// sign-in in a cookie.
func (s *Server[U]) limited(w http.ResponseWriter, r *http.Request, body any, check func() (U, string, error)) {
	s.limitedCodes(w, r, body, func() (U, string, []string, error) {
		u, token, err := check()
		return u, token, nil, err
	}, http.StatusOK)
}

// limitedCodes is limited for a check that may bring recovery codes.
func (s *Server[U]) limitedCodes(w http.ResponseWriter, r *http.Request, body any, check func() (U, string, []string, error), status int) {
	ip := clientNet(r)
	if !s.limiter.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	if !s.decode(w, r, body) {
		return
	}
	u, token, codes, err := check()
	if methods, ok := s.secondStep(w, err); ok {
		s.limiter.pass(r.Context(), ip)
		writeJSON(w, http.StatusAccepted, struct {
			MFA []string `json:"mfa"`
		}{methods})
		return
	}
	if err != nil {
		s.limiter.fail(r.Context(), ip)
		s.fail(w, r, err)
		return
	}
	s.signIn(w, r, ip, u, token, status, codes)
}

// secondStep keeps the sign-in err says waits for its second factor in the browser's cookie, and tells how it can
// finish.
func (s *Server[U]) secondStep(w http.ResponseWriter, err error) ([]string, bool) {
	var step *accounts.SecondStep
	if !errors.As(err, &step) {
		return nil, false
	}
	s.setCookie(w, mfaCookie, step.Token, int(accounts.SecondStepTTL.Seconds()))
	return step.Methods, true
}

// signIn ends a credential check that passed for u: its new session's cookie, the device's, and u with the recovery
// codes a passkey just made brought, shown this once.
func (s *Server[U]) signIn(w http.ResponseWriter, r *http.Request, ip string, u U, token string, status int, codes []string) {
	s.limiter.pass(r.Context(), ip)
	s.startSession(w, r, u, token)
	writeJSON(w, status, signedInBody[U]{u, codes})
}

// signedInBody is a sign-in's answer: the user's JSON, and the recovery codes beside its fields.
type signedInBody[U any] struct {
	User          U
	RecoveryCodes []string
}

func (b signedInBody[U]) MarshalJSON() ([]byte, error) {
	user, err := json.Marshal(b.User)
	if err != nil || len(b.RecoveryCodes) == 0 {
		return user, err
	}
	codes, err := json.Marshal(struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}{b.RecoveryCodes})
	if err != nil || len(user) < 2 || string(user) == "{}" {
		return codes, err
	}
	// The user's object, its last brace swapped for the codes' field.
	return append(append(user[:len(user)-1], ','), codes[1:]...), nil
}

// startSession sets the session's cookie and the device's, and ends the second step waiting, if any.
func (s *Server[U]) startSession(w http.ResponseWriter, r *http.Request, u U, token string) {
	if s.cookie(r, mfaCookie) != "" {
		s.setCookie(w, mfaCookie, "", -1)
	}
	s.setCookie(w, sessionCookie, token, int(accounts.SessionTTL.Seconds()))
	s.setCookie(w, deviceCookie, s.svc.DeviceToken(s.svc.Account(&u).ID), int(accounts.DeviceTTL.Seconds()))
}

// checked runs check, which needs the user's password or second factor, under the per-network failure limiter: a
// wrong one counts.
func (s *Server[U]) checked(w http.ResponseWriter, r *http.Request, body any, check func() error) bool {
	ip := clientNet(r)
	if !s.limiter.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return false
	}
	if !s.decode(w, r, body) {
		return false
	}
	if err := check(); err != nil {
		if errors.Is(err, accounts.ErrWrongPassword) || errors.Is(err, accounts.ErrWrongCode) || errors.Is(err, accounts.ErrCodeUsed) ||
			errors.Is(err, accounts.ErrPasskeyRefused) {
			s.limiter.fail(r.Context(), ip)
		}
		s.fail(w, r, err)
		return false
	}
	s.limiter.pass(r.Context(), ip)
	return true
}

// counted is a start anyone may make that the service keeps in memory until it ends (a passkey ceremony, a flow at a
// provider): each counts against the network.
func (s *Server[U]) counted(w http.ResponseWriter, r *http.Request) bool {
	ip := clientNet(r)
	if !s.ceremonies.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return false
	}
	s.ceremonies.fail(r.Context(), ip)
	return true
}

func (s *Server[U]) waits(w http.ResponseWriter, err error) bool {
	_, ok := s.secondStep(w, err)
	return ok
}
