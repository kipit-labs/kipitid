package http

import (
	"net/http"

	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// Adding and removing outside providers is kipitid's; signing in through them is accountshttp's.

func (a *API) providers(w http.ResponseWriter, r *http.Request) {
	ps, err := a.auth.Providers(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, ps, err)
}

func (a *API) addProvider(w http.ResponseWriter, r *http.Request) {
	var in auth.ProviderInput
	if decode(w, r, &in) {
		p, err := a.auth.AddProvider(r.Context(), a.user(r), in)
		reply(a, w, http.StatusCreated, p, err)
	}
}

func (a *API) removeProvider(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.RemoveProvider(r.Context(), a.user(r), r.PathValue("id")))
}

// providerSignIn turns sign-in through a provider off (PUT sign-in-off) or back on (DELETE).
func (a *API) providerSignIn(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noContent(a, w, a.auth.SetProviderSignIn(r.Context(), a.user(r), r.PathValue("id"), on))
	}
}
