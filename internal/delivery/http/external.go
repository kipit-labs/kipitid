package http

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// externalCookie binds a sign-in at an external provider to the browser that started it: it holds the flow's state.
const externalCookie = "kipitid_external"

// externalTTL is how long the browser has at the provider (the flow's own lifetime).
const externalTTL = 10 * 60

func (a *API) startExternal(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Page string `json:"page"`
	}
	a.external(w, r, &b, func() (auth.ExternalStart, error) {
		return a.auth.StartExternal(r.Context(), r.PathValue("id"), b.Page, a.sessionToken(r))
	})
}

func (a *API) startExternalInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	a.external(w, r, &b, func() (auth.ExternalStart, error) {
		return a.auth.StartExternalInvite(r.Context(), r.PathValue("id"), b.Token, b.Name, b.Username)
	})
}

// external starts a flow anyone may start, each counting against the network: the server keeps it until it ends.
func (a *API) external(w http.ResponseWriter, r *http.Request, body any, start func() (auth.ExternalStart, error)) {
	ip := clientNet(r)
	if !a.ceremonies.allow(r.Context(), ip) {
		tooMany(w)
		return
	}
	a.ceremonies.fail(r.Context(), ip)
	if !decode(w, r, body) {
		return
	}
	st, err := start()
	a.sendToProvider(w, st, err)
}

// sendToProvider answers with the provider's page to go to, the flow's state in the browser's cookie.
func (a *API) sendToProvider(w http.ResponseWriter, st auth.ExternalStart, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, externalCookie, st.State, externalTTL)
	writeJSON(w, http.StatusOK, st)
}

// link starts linking an identity to the signed-in account; a wrong password counts as a failed sign-in.
func (a *API) link(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Provider string `json:"provider"`
		Password string `json:"password"`
	}
	var st auth.ExternalStart
	c := current(r)
	if a.checked(w, r, &b, func() (err error) {
		st, err = a.auth.StartLink(r.Context(), c.user, c.session, b.Provider, b.Password)
		return err
	}) {
		a.sendToProvider(w, st, nil)
	}
}

// confirm starts the signed-in account, which has no password, confirming it's them at one of its providers.
func (a *API) confirm(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Provider string `json:"provider"`
	}
	c := current(r)
	a.external(w, r, &b, func() (auth.ExternalStart, error) {
		return a.auth.StartConfirm(r.Context(), c.user, c.session, b.Provider)
	})
}

// externalCallback is where providers send the browser back. It answers with a redirect: on to the next page once
// signed in or linked, back to the page the flow started from with ?external_error=<code> when it failed, or to
// the second step.
func (a *API) externalCallback(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !a.limiter.allow(r.Context(), ip) {
		http.Redirect(w, r, withError("/", "too_many_attempts"), http.StatusSeeOther)
		return
	}
	state := a.cookie(r, externalCookie)
	a.setCookie(w, externalCookie, "", -1) // a flow is used once
	done, err := a.auth.FinishExternal(r.Context(), state, r.URL.Query())
	if errors.Is(err, auth.ErrExternalExpired) { // a state that isn't this browser's flow
		a.limiter.fail(r.Context(), ip)
	} else {
		a.limiter.pass(r.Context(), ip)
	}
	var step *auth.SecondStep
	switch {
	case errors.As(err, &step):
		a.setCookie(w, mfaCookie, step.Token, int(auth.SecondStepTTL.Seconds()))
		http.Redirect(w, r, done.Page, http.StatusSeeOther)
	case err != nil:
		http.Redirect(w, r, withError(done.Page, a.code(err)), http.StatusSeeOther)
	default:
		if done.Session != "" {
			if a.cookie(r, mfaCookie) != "" {
				a.setCookie(w, mfaCookie, "", -1)
			}
			a.setSessionCookie(w, done.Session, int(auth.SessionTTL.Seconds()))
			a.setCookie(w, deviceCookie, a.auth.DeviceToken(done.User.ID), int(auth.DeviceTTL.Seconds()))
		}
		http.Redirect(w, r, done.Next, http.StatusSeeOther)
	}
}

// code is err's code for the web app to translate; one that isn't the person's to act on is logged.
func (a *API) code(err error) string {
	var ce *domain.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	a.log.Error("external sign-in", "err", err)
	return "internal"
}

// withError adds the error code to page's query, keeping its fragment (an invite's token).
func withError(page, code string) string {
	u, err := url.Parse(page)
	if err != nil {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	q.Set("external_error", code)
	u.RawQuery = q.Encode()
	return u.String()
}

func (a *API) identities(w http.ResponseWriter, r *http.Request) {
	ids, err := a.auth.Identities(r.Context(), user(r))
	reply(a, w, http.StatusOK, ids, err)
}

func (a *API) unlink(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	c := current(r)
	if a.checked(w, r, &b, func() error {
		return a.auth.Unlink(r.Context(), c.user, c.session, r.PathValue("id"), b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) providers(w http.ResponseWriter, r *http.Request) {
	ps, err := a.auth.Providers(r.Context(), user(r))
	reply(a, w, http.StatusOK, ps, err)
}

func (a *API) addProvider(w http.ResponseWriter, r *http.Request) {
	var in auth.ProviderInput
	if decode(w, r, &in) {
		p, err := a.auth.AddProvider(r.Context(), user(r), in)
		reply(a, w, http.StatusCreated, p, err)
	}
}

func (a *API) removeProvider(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.RemoveProvider(r.Context(), user(r), r.PathValue("id")))
}

// providerSignIn turns sign-in through a provider off (PUT sign-in-off) or back on (DELETE).
func (a *API) providerSignIn(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noContent(a, w, a.auth.SetProviderSignIn(r.Context(), user(r), r.PathValue("id"), on))
	}
}
