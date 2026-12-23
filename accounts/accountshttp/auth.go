package accountshttp

import (
	"cmp"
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
// whatever the address. Every sign-up made counts against the network, ten an hour; one refused (a typo, a taken
// username) doesn't, its failure counting as a credential check's does.
func (s *Server[U]) register(w http.ResponseWriter, r *http.Request) {
	var b struct {
		credentials
		// Language is the one the page is in, for the email; the browser's without it.
		Language string `json:"language"`
	}
	ip := clientNet(r)
	if !s.signups.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	defer s.signups.pass(r.Context(), ip)              // a refused sign-up uses no slot
	made := func() { s.signups.fail(r.Context(), ip) } // the limiter's record of an attempt, made here
	if !s.svc.EmailEnabled() {
		s.limitedCodes(w, r, &b, func() (U, string, []string, error) {
			u, token, codes, err := orPasskey(b.PasskeyAnswer, func() (U, string, error) {
				return s.svc.Register(r.Context(), b.Email, b.Name, b.Username, b.Password)
			}, func(p accounts.PasskeyAnswer) (U, string, []string, error) {
				return s.svc.RegisterWithPasskey(r.Context(), b.Email, b.Name, b.Username, p)
			})
			if err == nil {
				made()
			}
			return u, token, codes, err
		}, http.StatusCreated)
		return
	}
	if !s.decode(w, r, &b) {
		return
	}
	if err := s.svc.SignUp(r.Context(), b.Email, b.Name, b.Username, b.Password, cmp.Or(b.Language, r.Header.Get("Accept-Language"))); err != nil {
		s.fail(w, r, err)
		return
	}
	made()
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

// logout ends the session; one signed in at the home provider answers where to send the browser to sign out there
// too ({"redirect"}).
func (s *Server[U]) logout(w http.ResponseWriter, r *http.Request) {
	token := s.SessionToken(r)
	idToken := ""
	if s.o.Home != nil && token != "" {
		if _, sess, err := s.svc.Authenticate(r.Context(), token); err == nil {
			idToken = sess.IDToken
		}
	}
	if err := s.svc.Logout(r.Context(), token); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCookie(w, sessionCookie, "", -1)
	// A sign-in waiting for its second step goes too: "use another account" on that step signs out.
	if pending := s.cookie(r, mfaCookie); pending != "" {
		s.svc.ForgetSignIn(pending)
		s.setCookie(w, mfaCookie, "", -1)
	}
	if to := s.signOutURL(r, idToken); to != "" {
		writeJSON(w, http.StatusOK, struct {
			Redirect string `json:"redirect"`
		}{to})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// signOutURL is the home provider's sign-out for the session's idToken; "" for a session not signed in there, or a
// provider that can't be reached (signing out here is then all there is).
func (s *Server[U]) signOutURL(r *http.Request, idToken string) string {
	if idToken == "" {
		return ""
	}
	to, err := s.o.Home.SignOutURL(r.Context(), idToken)
	if err != nil {
		s.log.Warn("sign out at the home provider", "err", err)
	}
	return to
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
		Email    string `json:"email"`
	}
	s.limited(w, r, &b, func() (U, string, error) {
		return s.svc.ResetPassword(r.Context(), b.Token, b.Password, b.Email)
	})
}
