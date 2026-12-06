package http

import (
	"context"
	"net/http"
	"strings"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// The provision API: server to server, public routes whose credential is KIPITID_PROVISION_SECRET as a bearer token.

// Provisions are the provider's provision API, nil while OpenID Connect is off.
type Provisions interface {
	Provision(ctx context.Context, secret string, req provider.ProvisionRequest) (string, string, error)
	ProvisionedClient(ctx context.Context, secret, id string) (provider.AdminClient, error)
	Unprovision(ctx context.Context, secret, id string) error
	SetProvisionedAccess(ctx context.Context, secret, id string, access provider.Access) (provider.AdminClient, error)
	ProvisionGroups(ctx context.Context, secret string) ([]string, error)
}

// SetProvisions serves the provision API from p; called before serving.
func (a *API) SetProvisions(p Provisions) { a.provisions = p }

func (a *API) provision(w http.ResponseWriter, r *http.Request) {
	var b provider.ProvisionRequest
	if !a.provisionable(w, r) || !decode(w, r, &b) {
		return
	}
	id, secret, err := a.provisions.Provision(r.Context(), bearer(r), b)
	a.provisionDone(w, r, http.StatusCreated, struct {
		ClientID     string `json:"clientId"`
		ClientSecret string `json:"clientSecret"`
	}{id, secret}, err)
}

func (a *API) provisioned(w http.ResponseWriter, r *http.Request) {
	if !a.provisionable(w, r) {
		return
	}
	c, err := a.provisions.ProvisionedClient(r.Context(), bearer(r), r.PathValue("id"))
	a.provisionDone(w, r, http.StatusOK, c, err)
}

func (a *API) setProvisionedAccess(w http.ResponseWriter, r *http.Request) {
	var b provider.Access
	if !a.provisionable(w, r) || !decode(w, r, &b) {
		return
	}
	c, err := a.provisions.SetProvisionedAccess(r.Context(), bearer(r), r.PathValue("id"), b)
	a.provisionDone(w, r, http.StatusOK, c, err)
}

func (a *API) provisionGroups(w http.ResponseWriter, r *http.Request) {
	if !a.provisionable(w, r) {
		return
	}
	groups, err := a.provisions.ProvisionGroups(r.Context(), bearer(r))
	a.provisionDone(w, r, http.StatusOK, groups, err)
}

func (a *API) unprovision(w http.ResponseWriter, r *http.Request) {
	if !a.provisionable(w, r) {
		return
	}
	if err := a.provisions.Unprovision(r.Context(), bearer(r), r.PathValue("id")); err != nil {
		a.provisionDone(w, r, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// provisionable is whether the call may go on: the API is there, and its address hasn't tried too many secrets.
func (a *API) provisionable(w http.ResponseWriter, r *http.Request) bool {
	if a.provisions == nil {
		a.fail(w, domain.ErrNotFound)
		return false
	}
	if a.provisionLimiter.Failed(r) {
		tooMany(w)
		return false
	}
	return true
}

func (a *API) provisionDone(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if domain.IsKind(err, domain.ErrUnauthorized) {
		a.provisionLimiter.Fail(r)
	}
	reply(a, w, status, v, err)
}

// bearer is the request's bearer token, "" without one.
func bearer(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return ""
	}
	return token
}
