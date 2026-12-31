// Package http exposes the use cases over JSON/HTTP.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/people"
)

// Codes the API itself answers with, next to domain.Codes; each needs a translation under errors.<code> in
// web/app/src/locales.
var apiCodes = []string{"cross_origin", "too_many_attempts", "invalid_body", "not_found", "conflict", "invalid", "internal",
	"invalid_client"}

type API struct {
	auth *auth.Service
	acc  *accountshttp.Server[domain.User]
	cfg  config.Config
	log  *slog.Logger
	// grants and clients are the OpenID Connect provider's, nil while it is off.
	grants     Grants
	clients    Clients
	provisions Provisions
	// people is the apps' sync, nil without it.
	people *people.Service
	// provisionLimiter counts wrong provision secrets per address: 30 in 10 minutes, as the token endpoint's.
	provisionLimiter accountshttp.Limiter
	handler          http.Handler
}

// New serves the account routes (accountshttp) and kipitid's own beside them: health, branding, the apps people let
// sign them in, the admin's apps and outside providers.
func New(authSvc *auth.Service, cfg config.Config, log *slog.Logger) *API {
	a := &API{auth: authSvc, cfg: cfg, log: log, provisionLimiter: accountshttp.NewLimiter(30, 10*time.Minute)}
	mux := http.NewServeMux()
	a.acc = accountshttp.Mount(mux, authSvc, accountshttp.Options[domain.User]{Cookie: "kipitid", Secure: cfg.CookieSecure, Log: log,
		WriteError: func(w http.ResponseWriter, _ *http.Request, err error) { a.fail(w, err) },
		State:      func(ctx context.Context, st accounts.State[domain.User]) any { return authSvc.WithKipitid(ctx, st) },
		UpdateMe: func(ctx context.Context, me domain.User, decode func(any) error) (domain.User, error) {
			var p auth.Profile
			if err := decode(&p); err != nil {
				return domain.User{}, err
			}
			return authSvc.UpdateMe(ctx, me, p)
		},
		Public: publicRoutes})
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /api/me/apps", a.myApps)
	mux.HandleFunc("DELETE /api/me/apps/{id}", a.revokeApp)
	mux.HandleFunc("GET /api/me/back/{id}", a.back)
	mux.HandleFunc("GET /api/me/open-apps", a.openApps)
	mux.HandleFunc("GET /api/me/open-apps/{id}/logo", a.clientLogo)
	mux.HandleFunc("GET /api/me/picture", a.myPicture)
	mux.HandleFunc("PUT /api/me/picture", a.setPicture)
	mux.HandleFunc("DELETE /api/me/picture", a.removePicture)
	mux.HandleFunc("GET /api/pictures/{token}", a.publicPicture)
	mux.HandleFunc("GET /api/admin/users/{id}/picture", a.pictureOf)
	mux.HandleFunc("DELETE /api/admin/users/{id}/picture", a.removePictureOf)
	mux.HandleFunc("PUT /api/admin/branding", a.setBranding)
	mux.HandleFunc("PUT /api/admin/branding/logo", a.setLogo)
	mux.HandleFunc("DELETE /api/admin/branding/logo", a.removeLogo)
	mux.HandleFunc("GET /api/branding/logo", a.logo)
	mux.HandleFunc("GET /api/admin/clients", a.listClients)
	mux.HandleFunc("POST /api/admin/clients", a.createClient)
	mux.HandleFunc("PUT /api/admin/clients/{id}", a.updateClient)
	mux.HandleFunc("DELETE /api/admin/clients/{id}", a.deleteClient)
	mux.HandleFunc("PUT /api/admin/clients/{id}/theme", a.setClientTheme)
	mux.HandleFunc("PUT /api/admin/clients/{id}/calls/{app}", a.setClientCall)
	mux.HandleFunc("PUT /api/admin/clients/{id}/logo", a.setClientLogo)
	mux.HandleFunc("DELETE /api/admin/clients/{id}/logo", a.removeClientLogo)
	mux.HandleFunc("POST /api/admin/clients/{id}/secret", a.rotateClientSecret)
	mux.HandleFunc("DELETE /api/admin/clients/{id}/old-secret", a.endClientRotation)
	mux.HandleFunc("GET /api/admin/shared-groups", a.sharedGroups)
	mux.HandleFunc("POST /api/admin/shared-groups", a.createSharedGroup)
	mux.HandleFunc("DELETE /api/admin/shared-groups/{name}", a.deleteSharedGroup)
	mux.HandleFunc("POST /api/provision/clients", a.provision)
	mux.HandleFunc("PUT /api/provision/clients/{id}/access", a.setProvisionedAccess)
	mux.HandleFunc("GET /api/provision/groups", a.provisionGroups)
	mux.HandleFunc("GET /api/provision/clients/{id}", a.provisioned)
	mux.HandleFunc("DELETE /api/provision/clients/{id}", a.unprovision)
	mux.HandleFunc("GET /api/admin/providers", a.providers)
	mux.HandleFunc("POST /api/admin/providers", a.addProvider)
	mux.HandleFunc("DELETE /api/admin/providers/{id}", a.removeProvider)
	mux.HandleFunc("PUT /api/admin/providers/{id}/sign-in-off", a.providerSignIn(false))
	mux.HandleFunc("DELETE /api/admin/providers/{id}/sign-in-off", a.providerSignIn(true))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint", nil)
	})
	a.handler = a.acc.Protect(mux)
	return a
}

// publicRoutes are kipitid's own routes reachable without a session, beside the account routes' (accountshttp.Public).
var publicRoutes = []string{
	"GET /api/health",
	"GET /api/branding/logo",    // the sign-in pages show it
	"GET /api/pictures/{token}", // the picture claim: whoever has the address
	// a tool holding kipitid's environment (kipitiny): KIPITID_PROVISION_SECRET is the credential
	"POST /api/provision/clients", "GET /api/provision/clients/{id}", "DELETE /api/provision/clients/{id}",
	"PUT /api/provision/clients/{id}/access", "GET /api/provision/groups",
}

// user is the signed-in user accountshttp's session check put on the request.
func (a *API) user(r *http.Request) domain.User {
	u, _, _ := a.acc.User(r)
	return u
}

// SessionToken is the browser's session cookie, for the OpenID Connect routes outside the API.
func (a *API) SessionToken(r *http.Request) string { return a.acc.SessionToken(r) }

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.handler.ServeHTTP(w, r) }

func (a *API) fail(w http.ResponseWriter, err error) {
	var ce *domain.Error
	switch {
	case errors.As(err, &ce):
		writeError(w, status(ce.Kind), ce.Code, ce.Msg, ce.Params)
	case domain.IsKind(err, domain.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", err.Error(), nil)
	case domain.IsKind(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found", nil)
	case domain.IsKind(err, domain.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "already exists", nil)
	case errors.Is(err, context.Canceled):
		// The client went away (a reload, a closed tab): nobody reads the answer.
		a.log.Debug("request canceled", "err", err)
		w.WriteHeader(499)
	default:
		a.log.Error("request failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error", nil)
	}
}

func status(kind error) int {
	switch {
	case domain.IsKind(kind, domain.ErrUnauthorized):
		return http.StatusUnauthorized
	case domain.IsKind(kind, domain.ErrForbidden):
		return http.StatusForbidden
	case domain.IsKind(kind, domain.ErrConflict):
		return http.StatusConflict
	case domain.IsKind(kind, domain.ErrNotFound):
		return http.StatusNotFound
	case domain.IsKind(kind, domain.ErrLimited):
		return http.StatusTooManyRequests
	case errors.Is(kind, domain.ErrGone):
		return http.StatusGone
	default:
		return http.StatusBadRequest
	}
}

// decode reads a JSON body into v. Only application/json is read: a cross-site form can't send it.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusBadRequest, "invalid_body", "the body must be JSON (Content-Type: application/json)", nil)
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "invalid JSON body: "+err.Error(), nil)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type apiError struct {
	Error  string         `json:"error"`
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, msg string, params map[string]any) {
	writeJSON(w, status, apiError{Error: msg, Code: code, Params: params})
}

func reply(a *API, w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, status, v)
}

func noContent(a *API, w http.ResponseWriter, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func tooMany(w http.ResponseWriter) {
	writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many attempts, try again later", nil)
}
