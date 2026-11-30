package http

import (
	"errors"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// credentials make an account: a password, or with a ceremony a passkey (auth.PasskeyAnswer).
type credentials struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`
	auth.PasskeyAnswer
}

// orPasskey makes the account with the passkey when the request brings one, else with the password.
func orPasskey(p auth.PasskeyAnswer, password func() (domain.User, string, error),
	passkey func(auth.PasskeyAnswer) (domain.User, string, []string, error)) (domain.User, string, []string, error) {
	if p.Ceremony != "" {
		return passkey(p)
	}
	u, token, err := password()
	return u, token, nil, err
}

func (a *API) authState(w http.ResponseWriter, r *http.Request) {
	st, err := a.auth.AuthState(r.Context(), a.sessionToken(r))
	// Signed in too: an app asking for a new sign-in (prompt=login) waits on its second step.
	if err == nil {
		st.MFA = a.auth.PendingMethods(r.Context(), a.cookie(r, mfaCookie))
	}
	reply(a, w, http.StatusOK, st, err)
}

func (a *API) setup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		credentials
		SetupToken string `json:"setupToken"`
	}
	a.limitedCodes(w, r, &b, func() (domain.User, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (domain.User, string, error) {
			return a.auth.Setup(r.Context(), b.SetupToken, b.Email, b.Name, b.Username, b.Password)
		}, func(p auth.PasskeyAnswer) (domain.User, string, []string, error) {
			return a.auth.SetupWithPasskey(r.Context(), b.SetupToken, b.Email, b.Name, b.Username, p)
		})
	}, http.StatusCreated)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	a.limited(w, r, &b, func() (domain.User, string, error) {
		return a.auth.Login(r.Context(), b.Email, b.Password, a.cookie(r, deviceCookie))
	})
}

// register makes the account at once, or, on a server sending email, mails its link and answers 202 {verify: true}
// whatever the address; each of those counts against the address, as a reset email does.
func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var b credentials
	if !a.auth.EmailEnabled() {
		a.limitedCodes(w, r, &b, func() (domain.User, string, []string, error) {
			return orPasskey(b.PasskeyAnswer, func() (domain.User, string, error) {
				return a.auth.Register(r.Context(), b.Email, b.Name, b.Username, b.Password)
			}, func(p auth.PasskeyAnswer) (domain.User, string, []string, error) {
				return a.auth.RegisterWithPasskey(r.Context(), b.Email, b.Name, b.Username, p)
			})
		}, http.StatusCreated)
		return
	}
	ip := clientNet(r)
	if !a.resets.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	a.resets.fail(r.Context(), ip)
	if !decode(w, r, &b) {
		return
	}
	if err := a.auth.SignUp(r.Context(), b.Email, b.Name, b.Username, b.Password); err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"verify": true})
}

func (a *API) verifySignUp(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
		auth.PasskeyAnswer
	}
	a.limitedCodes(w, r, &b, func() (domain.User, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (domain.User, string, error) { return a.auth.VerifySignUp(r.Context(), b.Token) },
			func(p auth.PasskeyAnswer) (domain.User, string, []string, error) {
				return a.auth.VerifySignUpWithPasskey(r.Context(), b.Token, p)
			})
	}, http.StatusCreated)
}

func (a *API) acceptInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token string `json:"token"`
		credentials
	}
	a.limitedCodes(w, r, &b, func() (domain.User, string, []string, error) {
		return orPasskey(b.PasskeyAnswer, func() (domain.User, string, error) {
			return a.auth.AcceptInvite(r.Context(), b.Token, b.Name, b.Username, b.Password)
		}, func(p auth.PasskeyAnswer) (domain.User, string, []string, error) {
			return a.auth.AcceptInviteWithPasskey(r.Context(), b.Token, b.Name, b.Username, p)
		})
	}, http.StatusCreated)
}

// previewInvite tells the holder of an invite link which email it is for. A token that matches no live invite counts
// against the network as a wrong password does, so guessing tokens here is no faster than at accept.
func (a *API) previewInvite(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !a.limiter.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &b) {
		return
	}
	email, err := a.auth.PreviewInvite(r.Context(), b.Token)
	if errors.Is(err, auth.ErrInvalidInvite) {
		a.limiter.fail(r.Context(), ip)
	} else {
		a.limiter.pass(r.Context(), ip)
	}
	reply(a, w, http.StatusOK, struct {
		Email string `json:"email"`
	}{email}, err)
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.auth.Logout(r.Context(), a.sessionToken(r)); err != nil {
		a.fail(w, err)
		return
	}
	a.setSessionCookie(w, "", -1)
	// A sign-in waiting for its second step goes too: "use another account" on that step signs out.
	if pending := a.cookie(r, mfaCookie); pending != "" {
		a.auth.ForgetSignIn(pending)
		a.setCookie(w, mfaCookie, "", -1)
	}
	w.WriteHeader(http.StatusNoContent)
}

// forgotPassword emails a reset link. Every request counts against the IP, found or not: each may send an email.
func (a *API) forgotPassword(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !a.resets.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	a.resets.fail(r.Context(), ip)
	var b struct {
		Email string `json:"email"`
	}
	if decode(w, r, &b) {
		noContent(a, w, a.auth.RequestPasswordReset(r.Context(), b.Email))
	}
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	a.limited(w, r, &b, func() (domain.User, string, error) {
		return a.auth.ResetPassword(r.Context(), b.Token, b.Password)
	})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, user(r))
}

func (a *API) updateMe(w http.ResponseWriter, r *http.Request) {
	var p auth.Profile
	if !decode(w, r, &p) {
		return
	}
	u, err := a.auth.UpdateMe(r.Context(), user(r), p)
	reply(a, w, http.StatusOK, u, err)
}

func (a *API) setUsername(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Username string `json:"username"`
	}
	if !decode(w, r, &b) {
		return
	}
	u, err := a.auth.SetUsername(r.Context(), user(r), b.Username)
	reply(a, w, http.StatusOK, u, err)
}

// deleteMe deletes the account; wrong passwords count against the IP like failed sign-ins.
func (a *API) deleteMe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Password string `json:"password"`
	}
	if a.checked(w, r, &b, func() error {
		c := current(r)
		return a.auth.DeleteMe(r.Context(), c.user, c.session, b.Password)
	}) {
		a.setSessionCookie(w, "", -1)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) changePassword(w http.ResponseWriter, r *http.Request) {
	var b struct {
		CurrentPassword string `json:"currentPassword"`
		Password        string `json:"password"`
	}
	c := current(r)
	if a.checked(w, r, &b, func() error {
		return a.auth.ChangePassword(r.Context(), c.user, c.session, b.CurrentPassword, b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) sessions(w http.ResponseWriter, r *http.Request) {
	c := current(r)
	list, err := a.auth.Sessions(r.Context(), c.user, c.session)
	reply(a, w, http.StatusOK, list, err)
}

func (a *API) revokeSession(w http.ResponseWriter, r *http.Request) {
	c := current(r)
	noContent(a, w, a.auth.RevokeSession(r.Context(), c.user, c.session, r.PathValue("id")))
}

func (a *API) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	c := current(r)
	noContent(a, w, a.auth.RevokeOtherSessions(r.Context(), c.user, c.session))
}
