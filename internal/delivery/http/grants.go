package http

import (
	"context"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// Grants are the apps people let sign them in, the way back to one, and those they may open: the OpenID Connect provider's, none without
// apps.
type Grants interface {
	Apps(ctx context.Context, u domain.User) ([]provider.App, error)
	RevokeApp(ctx context.Context, u domain.User, clientID string) error
	Back(ctx context.Context, u domain.User, clientID string) (provider.Back, error)
	OpenApps(ctx context.Context, u domain.User) ([]provider.OpenApp, error)
	ClientLogo(ctx context.Context, u domain.User, clientID string) ([]byte, string, error)
}

// SetGrants serves the account page's apps from g; called before serving.
func (a *API) SetGrants(g Grants) { a.grants = g }

func (a *API) myApps(w http.ResponseWriter, r *http.Request) {
	if a.grants == nil {
		writeJSON(w, http.StatusOK, []provider.App{})
		return
	}
	list, err := a.grants.Apps(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, list, err)
}

func (a *API) revokeApp(w http.ResponseWriter, r *http.Request) {
	if a.grants == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.grants.RevokeApp(r.Context(), a.user(r), r.PathValue("id")))
}

// back is the account page's link back to the app that opened it (?from=<client_id>), from the app's registration.
func (a *API) back(w http.ResponseWriter, r *http.Request) {
	if a.grants == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	b, err := a.grants.Back(r.Context(), a.user(r), r.PathValue("id"))
	reply(a, w, http.StatusOK, b, err)
}

// openApps are the apps of the Apps page: those the person may sign in to.
func (a *API) openApps(w http.ResponseWriter, r *http.Request) {
	if a.grants == nil {
		writeJSON(w, http.StatusOK, []provider.OpenApp{})
		return
	}
	list, err := a.grants.OpenApps(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, list, err)
}

// clientLogo is an app's logo, for the people who may sign in to it.
func (a *API) clientLogo(w http.ResponseWriter, r *http.Request) {
	if a.grants == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	logo, hash, err := a.grants.ClientLogo(r.Context(), a.user(r), r.PathValue("id"))
	a.sendLogo(w, r, logo, hash, "private", err)
}
