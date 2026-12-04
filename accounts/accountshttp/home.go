package accountshttp

import (
	"errors"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// SignInHome signs in whom the app's home provider vouched for, from the app's sign-in callback (the client module's
// App.SignIn, on a request through Protect): the session's cookies, or the second step's (nil then too: the page the
// sign-in lands on shows the step, from GET /api/auth/state). accounts.ErrLinkRequired and the other refusals are the
// app's to answer: hold the sign-in for the link step (the client module's HoldLink), or show the error.
func (s *Server[U]) SignInHome(w http.ResponseWriter, r *http.Request, id accounts.Identity) error {
	u, token, err := s.svc.SignInHome(r.Context(), id)
	if s.waits(w, err) {
		return nil
	}
	if err != nil {
		return err
	}
	s.startSession(w, r, u, token)
	return nil
}

// pendingLink is the email of the sign-in waiting for the link step, for the page to show, and whether a passkey can
// link the account (the state's passkeys don't say, local login off).
func (s *Server[U]) pendingLink(w http.ResponseWriter, r *http.Request) {
	id, ok := s.o.Home.Pending(r)
	if !ok {
		s.fail(w, r, accounts.ErrLinkExpired)
		return
	}
	passkey := false
	var err error
	if !s.o.PasskeysOff {
		passkey, err = s.svc.LinkHomePasskeys(r.Context(), id)
	}
	s.reply(w, r, http.StatusOK, struct {
		Email   string `json:"email"`
		Passkey bool   `json:"passkey,omitempty"`
	}{id.Email, passkey}, err)
}

// linkHome hands the account over to the home provider with its password, counted as a sign-in is.
func (s *Server[U]) linkHome(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	s.limited(w, r, &b, func() (U, string, error) {
		return s.claimed(r, func(id accounts.Identity) (U, string, error) {
			return s.svc.LinkHome(r.Context(), id, b.Password, s.cookie(r, deviceCookie))
		})
	})
}

func (s *Server[U]) linkHomeOptions(w http.ResponseWriter, r *http.Request) {
	s.ceremony(w, r, nil, s.svc.LinkHomeOptions)
}

func (s *Server[U]) linkHomeWithPasskey(w http.ResponseWriter, r *http.Request) {
	var b passkeyAnswer
	s.limited(w, r, &b, func() (U, string, error) {
		return s.claimed(r, func(id accounts.Identity) (U, string, error) {
			return s.svc.LinkHomeWithPasskey(r.Context(), id, b.Ceremony, b.Credential)
		})
	})
}

// claimed runs link on the browser's held sign-in, one request at a time: it is used up once linked or waiting for
// its second step, and given back for another try otherwise, until it expires.
func (s *Server[U]) claimed(r *http.Request, link func(accounts.Identity) (U, string, error)) (U, string, error) {
	id, release, ok := s.o.Home.Claim(r)
	if !ok {
		var none U
		return none, "", accounts.ErrLinkExpired
	}
	u, token, err := link(id)
	var step *accounts.SecondStep
	release(err == nil || errors.As(err, &step))
	return u, token, err
}

// dropLink ends the sign-in waiting for the link step: the person chose another account.
func (s *Server[U]) dropLink(w http.ResponseWriter, r *http.Request) {
	s.o.Home.Drop(w, r)
	w.WriteHeader(http.StatusNoContent)
}
