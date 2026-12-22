package accountshttp

import (
	"encoding/json"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// passkeyAnswer is the browser's answer to a passkey ceremony.
type passkeyAnswer struct {
	Ceremony   string          `json:"ceremony"`
	Credential json.RawMessage `json:"credential"`
}

type passwordBody struct {
	Password string `json:"password"`
}

// finishSignIn passes the second factor of the sign-in this browser started with its password.
func (s *Server[U]) finishSignIn(w http.ResponseWriter, r *http.Request) {
	var p accounts.Proof
	s.limited(w, r, &p, func() (U, string, error) {
		p.Device = s.cookie(r, deviceCookie)
		return s.svc.FinishSignIn(r.Context(), s.cookie(r, mfaCookie), p)
	})
}

func (s *Server[U]) secondStepOptions(w http.ResponseWriter, r *http.Request) {
	s.ceremony(w, r, nil, func() (accounts.Ceremony, error) {
		return s.svc.SecondStepOptions(r.Context(), s.cookie(r, mfaCookie))
	})
}

func (s *Server[U]) passkeySignIn(w http.ResponseWriter, r *http.Request) {
	var b passkeyAnswer
	s.limited(w, r, &b, func() (U, string, error) {
		return s.svc.PasskeySignIn(r.Context(), b.Ceremony, b.Credential)
	})
}

func (s *Server[U]) passkeySignInOptions(w http.ResponseWriter, r *http.Request) {
	s.ceremony(w, r, nil, s.svc.SignInOptions)
}

// newAccountOptions starts making the passkey of an account the next request makes (setup, sign-up, an invite).
func (s *Server[U]) newAccountOptions(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Label string `json:"label"`
		Name  string `json:"name"`
	}
	s.ceremony(w, r, &b, func() (accounts.Ceremony, error) { return s.svc.NewAccountOptions(b.Label, b.Name) })
}

// ceremony starts a passkey ceremony, counted against the network. body is what the request carries ({} for nil).
func (s *Server[U]) ceremony(w http.ResponseWriter, r *http.Request, body any, start func() (accounts.Ceremony, error)) {
	if !s.counted(w, r) {
		return
	}
	if body == nil {
		body = &struct{}{}
	}
	if s.decode(w, r, body) {
		c, err := start()
		s.reply(w, r, http.StatusOK, c, err)
	}
}

func (s *Server[U]) mfaState(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.MFAState(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, st, err)
}

// stepUp passes a second factor again, as admin actions need one within minutes.
func (s *Server[U]) stepUp(w http.ResponseWriter, r *http.Request) {
	var p accounts.Proof
	c := s.current(r)
	if s.checked(w, r, &p, func() error {
		p.Device = s.cookie(r, deviceCookie)
		return s.svc.StepUp(r.Context(), c.user, c.session, p)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server[U]) stepUpOptions(w http.ResponseWriter, r *http.Request) {
	s.ceremony(w, r, nil, func() (accounts.Ceremony, error) { return s.svc.StepUpOptions(r.Context(), s.current(r).user) })
}

func (s *Server[U]) beginTOTP(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	var setup accounts.TOTPSetup
	c := s.current(r)
	if s.checked(w, r, &b, func() (err error) {
		setup, err = s.svc.BeginTOTP(r.Context(), c.user, c.session, b.Password)
		return err
	}) {
		writeJSON(w, http.StatusOK, setup)
	}
}

func (s *Server[U]) enableTOTP(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string `json:"code"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	c := s.current(r)
	codes, err := s.svc.EnableTOTP(r.Context(), c.user, c.session, b.Code)
	s.reply(w, r, http.StatusOK, struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}{codes}, err)
}

func (s *Server[U]) disableTOTP(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	c := s.current(r)
	if s.checked(w, r, &b, func() error { return s.svc.DisableTOTP(r.Context(), c.user, c.session, b.Password, b.Code) }) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server[U]) passkeyOptions(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	var cer accounts.Ceremony
	c := s.current(r)
	if s.checked(w, r, &b, func() (err error) {
		cer, err = s.svc.PasskeyOptions(r.Context(), c.user, c.session, b.Password)
		return err
	}) {
		writeJSON(w, http.StatusOK, cer)
	}
}

func (s *Server[U]) addPasskey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		passkeyAnswer
		Name string `json:"name"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	c := s.current(r)
	p, err := s.svc.AddPasskey(r.Context(), c.user, c.session, b.Ceremony, b.Name, b.Credential)
	s.reply(w, r, http.StatusCreated, p, err)
}

func (s *Server[U]) renamePasskey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if s.decode(w, r, &b) {
		c := s.current(r)
		s.noContent(w, r, s.svc.RenamePasskey(r.Context(), c.user, c.session, r.PathValue("id"), b.Name))
	}
}

func (s *Server[U]) deletePasskey(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	c := s.current(r)
	if s.checked(w, r, &b, func() error {
		return s.svc.DeletePasskey(r.Context(), c.user, c.session, r.PathValue("id"), b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// recoverOptions starts adding a passkey with a reset link, each start counted against the network as a ceremony.
func (s *Server[U]) recoverOptions(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
	}
	if s.counted(w, r) && s.decode(w, r, &b) {
		st, err := s.svc.RecoverOptions(r.Context(), b.Token)
		s.reply(w, r, http.StatusOK, st, err)
	}
}

// recoverWithPasskey adds the passkey with the reset link and signs in with it; a failure counts against the network
// as a wrong password does. The recovery codes it brought are shown this once.
func (s *Server[U]) recoverWithPasskey(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !s.limiter.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	var b struct {
		passkeyAnswer
		Token string `json:"token"`
		Code  string `json:"code"`
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	u, token, added, err := s.svc.RecoverWithPasskey(r.Context(), b.Token, b.Code, b.Email, b.Ceremony, b.Name, b.Credential)
	if err != nil {
		s.limiter.fail(r.Context(), ip)
		s.fail(w, r, err)
		return
	}
	s.signIn(w, r, ip, u, token, http.StatusOK, added.RecoveryCodes)
}
