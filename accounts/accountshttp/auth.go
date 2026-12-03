package accountshttp

import (
	"errors"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// credentials make an account: a password, or with a ceremony a passkey (accounts.PasskeyAnswer).
type credentials struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`
	accounts.PasskeyAnswer
}

// orPasskey makes the account with the passkey when the request brings one, else with the password.
func orPasskey[U any](p accounts.PasskeyAnswer, password func() (U, string, error),
	passkey func(accounts.PasskeyAnswer) (U, string, []string, error)) (U, string, []string, error) {
	if p.Ceremony != "" {
		return passkey(p)
	}
	u, token, err := password()
	return u, token, nil, err
}

func (s *Server[U]) authState(w http.ResponseWriter, r *http.Request) {
	st, err := s.svc.State(r.Context(), s.SessionToken(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Signed in too: an app asking for a new sign-in (prompt=login) waits on its second step.
	st.MFA = s.svc.PendingMethods(r.Context(), s.cookie(r, mfaCookie))
	var body any = st
	if s.o.State != nil {
		body = s.o.State(r.Context(), st)
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server[U]) setup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		credentials
		SetupToken string `json:"setupToken"`
	}
	s.limitedCodes(w, r, &b, func() (U, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (U, string, error) {
			return s.svc.Setup(r.Context(), b.SetupToken, b.Email, b.Name, b.Username, b.Password)
		}, func(p accounts.PasskeyAnswer) (U, string, []string, error) {
			return s.svc.SetupWithPasskey(r.Context(), b.SetupToken, b.Email, b.Name, b.Username, p)
		})
	}, http.StatusCreated)
}

func (s *Server[U]) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	s.limited(w, r, &b, func() (U, string, error) {
		return s.svc.Login(r.Context(), b.Email, b.Password, s.cookie(r, deviceCookie))
	})
}

// register makes the account at once, or, on a server sending email, mails its link and answers 202 {verify: true}
// whatever the address; each of those counts against the network, as a reset email does.
func (s *Server[U]) register(w http.ResponseWriter, r *http.Request) {
	var b credentials
	if !s.svc.EmailEnabled() {
		s.limitedCodes(w, r, &b, func() (U, string, []string, error) {
			return orPasskey(b.PasskeyAnswer, func() (U, string, error) {
				return s.svc.Register(r.Context(), b.Email, b.Name, b.Username, b.Password)
			}, func(p accounts.PasskeyAnswer) (U, string, []string, error) {
				return s.svc.RegisterWithPasskey(r.Context(), b.Email, b.Name, b.Username, p)
			})
		}, http.StatusCreated)
		return
	}
	ip := clientNet(r)
	if !s.resets.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	s.resets.fail(r.Context(), ip)
	if !s.decode(w, r, &b) {
		return
	}
	if err := s.svc.SignUp(r.Context(), b.Email, b.Name, b.Username, b.Password); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"verify": true})
}

func (s *Server[U]) verifySignUp(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
		accounts.PasskeyAnswer
	}
	s.limitedCodes(w, r, &b, func() (U, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (U, string, error) { return s.svc.VerifySignUp(r.Context(), b.Token) },
			func(p accounts.PasskeyAnswer) (U, string, []string, error) {
				return s.svc.VerifySignUpWithPasskey(r.Context(), b.Token, p)
			})
	}, http.StatusCreated)
}

func (s *Server[U]) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
		credentials
	}
	s.limitedCodes(w, r, &b, func() (U, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (U, string, error) {
			return s.svc.AcceptInvite(r.Context(), b.Token, b.Name, b.Username, b.Password)
		}, func(p accounts.PasskeyAnswer) (U, string, []string, error) {
			return s.svc.AcceptInviteWithPasskey(r.Context(), b.Token, b.Name, b.Username, p)
		})
	}, http.StatusCreated)
}

// previewInvite tells the holder of an invite link which email it is for. A token that matches no live invite counts
// against the network as a wrong password does, so guessing tokens here is no faster than at accept.
func (s *Server[U]) previewInvite(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !s.limiter.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	email, err := s.svc.PreviewInvite(r.Context(), b.Token)
	if errors.Is(err, accounts.ErrInvalidInvite) {
		s.limiter.fail(r.Context(), ip)
	} else {
		s.limiter.pass(r.Context(), ip)
	}
	s.reply(w, r, http.StatusOK, struct {
		Email string `json:"email"`
	}{email}, err)
}

func (s *Server[U]) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.Logout(r.Context(), s.SessionToken(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCookie(w, sessionCookie, "", -1)
	// A sign-in waiting for its second step goes too: "use another account" on that step signs out.
	if pending := s.cookie(r, mfaCookie); pending != "" {
		s.svc.ForgetSignIn(pending)
		s.setCookie(w, mfaCookie, "", -1)
	}
	w.WriteHeader(http.StatusNoContent)
}

// forgotPassword emails a reset link. Every request counts against the network, found or not: each may send an email.
func (s *Server[U]) forgotPassword(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !s.resets.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	s.resets.fail(r.Context(), ip)
	var b struct {
		Email string `json:"email"`
	}
	if s.decode(w, r, &b) {
		s.noContent(w, r, s.svc.RequestPasswordReset(r.Context(), b.Email))
	}
}

func (s *Server[U]) resetPassword(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	s.limited(w, r, &b, func() (U, string, error) {
		return s.svc.ResetPassword(r.Context(), b.Token, b.Password)
	})
}
