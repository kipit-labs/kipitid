package http

import (
	"context"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

// Clients are the apps admins make in the admin panel: the OpenID Connect provider's, none while it is off.
type Clients interface {
	AdminClients(ctx context.Context, me domain.User) ([]provider.AdminClient, error)
	CreateClient(ctx context.Context, me domain.User, id string, set provider.ClientSettings) (provider.AdminClient, string, error)
	UpdateClient(ctx context.Context, me domain.User, id string, set provider.ClientSettings) (provider.AdminClient, error)
	RotateClientSecret(ctx context.Context, me domain.User, id string) (string, error)
	EndClientRotation(ctx context.Context, me domain.User, id string) error
	DeleteClient(ctx context.Context, me domain.User, id string) error
	SetClientLogo(ctx context.Context, me domain.User, id string, data []byte) error
	RemoveClientLogo(ctx context.Context, me domain.User, id string) error
	SetTheme(ctx context.Context, me domain.User, id string, on bool) error
	SetCall(ctx context.Context, me domain.User, caller, callee string, access provider.CallAccess) error
	SharedGroups(ctx context.Context, me domain.User) ([]provider.AdminGroup, error)
	CreateSharedGroup(ctx context.Context, me domain.User, name string) error
	DeleteSharedGroup(ctx context.Context, me domain.User, name string) error
}

// errOIDCOff refuses to add an app while OpenID Connect is off.
var errOIDCOff = domain.Coded(domain.ErrInvalid, "oidc_off", "OpenID Connect is off: set KIPITID_SECRET_KEY to add apps")

// SetClients serves the admin panel's apps from c; called before serving.
func (a *API) SetClients(c Clients) { a.clients = c }

func (a *API) listClients(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil { // protect let only an admin in
		writeJSON(w, http.StatusOK, []provider.AdminClient{})
		return
	}
	list, err := a.clients.AdminClients(r.Context(), a.user(r))
	for i := range list {
		list[i].NoBlocks = a.people != nil && a.people.Unaware(list[i].ID)
	}
	reply(a, w, http.StatusOK, list, err)
}

func (a *API) createClient(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID string `json:"id"`
		provider.ClientSettings
	}
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, errOIDCOff)
		return
	}
	c, secret, err := a.clients.CreateClient(r.Context(), a.user(r), b.ID, b.ClientSettings)
	reply(a, w, http.StatusCreated, struct {
		Client provider.AdminClient `json:"client"`
		Secret string               `json:"secret"`
	}{c, secret}, err)
}

func (a *API) updateClient(w http.ResponseWriter, r *http.Request) {
	var b provider.ClientSettings
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	c, err := a.clients.UpdateClient(r.Context(), a.user(r), r.PathValue("id"), b)
	reply(a, w, http.StatusOK, c, err)
}

func (a *API) rotateClientSecret(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	secret, err := a.clients.RotateClientSecret(r.Context(), a.user(r), r.PathValue("id"))
	reply(a, w, http.StatusOK, struct {
		Secret string `json:"secret"`
	}{secret}, err)
}

func (a *API) endClientRotation(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.EndClientRotation(r.Context(), a.user(r), r.PathValue("id")))
}

func (a *API) deleteClient(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.DeleteClient(r.Context(), a.user(r), r.PathValue("id")))
}

func (a *API) setClientTheme(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.SetTheme(r.Context(), a.user(r), r.PathValue("id"), b.On))
}

// setClientCall says what an app may do at another one: "none", "read", "write", which reads too, or "full".
func (a *API) setClientCall(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Access provider.CallAccess `json:"access"`
	}
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.SetCall(r.Context(), a.user(r), r.PathValue("id"), r.PathValue("app"), b.Access))
}

// setClientLogo takes the logo as the request's body, an image file.
func (a *API) setClientLogo(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	data, ok := logoBody(w, r)
	if !ok {
		return
	}
	noContent(a, w, a.clients.SetClientLogo(r.Context(), a.user(r), r.PathValue("id"), data))
}

func (a *API) removeClientLogo(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.RemoveClientLogo(r.Context(), a.user(r), r.PathValue("id")))
}

func (a *API) sharedGroups(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil { // protect let only an admin in
		writeJSON(w, http.StatusOK, []provider.AdminGroup{})
		return
	}
	list, err := a.clients.SharedGroups(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, list, err)
}

func (a *API) createSharedGroup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &b) {
		return
	}
	if a.clients == nil {
		a.fail(w, errOIDCOff)
		return
	}
	noContent(a, w, a.clients.CreateSharedGroup(r.Context(), a.user(r), b.Name))
}

func (a *API) deleteSharedGroup(w http.ResponseWriter, r *http.Request) {
	if a.clients == nil {
		a.fail(w, domain.ErrNotFound)
		return
	}
	noContent(a, w, a.clients.DeleteSharedGroup(r.Context(), a.user(r), r.PathValue("name")))
}
