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

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// Codes the API itself answers with, next to domain.Codes; each needs a translation under errors.<code> in
// web/app/src/locales.
var apiCodes = []string{"cross_origin", "too_many_attempts", "invalid_body", "not_found", "conflict", "invalid", "internal",
	"invalid_client"}

type API struct {
	auth *auth.Service
	cfg  config.Config
	log  *slog.Logger
	// limiter counts failed credential checks per IP; resets counts every reset email asked for; ceremonies every
	// passkey ceremony and external sign-in started, which the server keeps in memory until it ends.
	limiter    *failLimiter
	resets     *failLimiter
	ceremonies *failLimiter
	grants     Grants
	clients    Clients
	handler    http.Handler
}

func New(authSvc *auth.Service, cfg config.Config, log *slog.Logger) *API {
	a := &API{auth: authSvc, cfg: cfg, log: log, limiter: newFailLimiter(10, 15*time.Minute), resets: newFailLimiter(5, 15*time.Minute),
		ceremonies: newFailLimiter(30, 15*time.Minute)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("GET /api/auth/state", a.authState)
	mux.HandleFunc("POST /api/auth/setup", a.setup)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/register", a.register)
	mux.HandleFunc("POST /api/auth/register/verify", a.verifySignUp)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
	mux.HandleFunc("POST /api/auth/password/forgot", a.forgotPassword)
	mux.HandleFunc("POST /api/auth/password/reset", a.resetPassword)
	mux.HandleFunc("POST /api/auth/recover/options", a.recoverOptions)
	mux.HandleFunc("POST /api/auth/recover", a.recoverWithPasskey)
	mux.HandleFunc("POST /api/invites/preview", a.previewInvite)
	mux.HandleFunc("POST /api/invites/accept", a.acceptInvite)
	mux.HandleFunc("GET /api/me", a.me)
	mux.HandleFunc("PATCH /api/me", a.updateMe)
	mux.HandleFunc("DELETE /api/me", a.deleteMe)
	mux.HandleFunc("PUT /api/me/password", a.changePassword)
	mux.HandleFunc("PUT /api/me/username", a.setUsername)
	mux.HandleFunc("GET /api/me/sessions", a.sessions)
	mux.HandleFunc("DELETE /api/me/sessions", a.revokeOtherSessions)
	mux.HandleFunc("DELETE /api/me/sessions/{id}", a.revokeSession)
	mux.HandleFunc("GET /api/me/apps", a.myApps)
	mux.HandleFunc("DELETE /api/me/apps/{id}", a.revokeApp)
	mux.HandleFunc("GET /api/me/back/{id}", a.back)
	mux.HandleFunc("POST /api/auth/mfa", a.finishSignIn)
	mux.HandleFunc("POST /api/auth/mfa/options", a.secondStepOptions)
	mux.HandleFunc("POST /api/auth/passkey", a.passkeySignIn)
	mux.HandleFunc("POST /api/auth/passkey/options", a.passkeySignInOptions)
	mux.HandleFunc("POST /api/auth/new-account/options", a.newAccountOptions)
	mux.HandleFunc("GET /api/me/mfa", a.mfaState)
	mux.HandleFunc("POST /api/me/mfa", a.stepUp)
	mux.HandleFunc("POST /api/me/mfa/options", a.stepUpOptions)
	mux.HandleFunc("POST /api/me/totp", a.beginTOTP)
	mux.HandleFunc("PUT /api/me/totp", a.enableTOTP)
	mux.HandleFunc("DELETE /api/me/totp", a.disableTOTP)
	mux.HandleFunc("POST /api/me/passkeys/options", a.passkeyOptions)
	mux.HandleFunc("POST /api/me/passkeys", a.addPasskey)
	mux.HandleFunc("PATCH /api/me/passkeys/{id}", a.renamePasskey)
	mux.HandleFunc("DELETE /api/me/passkeys/{id}", a.deletePasskey)
	mux.HandleFunc("GET /api/admin/users", a.users)
	mux.HandleFunc("POST /api/admin/users/{id}/password-link", a.passwordLink)
	mux.HandleFunc("POST /api/admin/users/{id}/recovery-link", a.recoveryLink)
	mux.HandleFunc("PUT /api/admin/users/{id}/ban", a.ban)
	mux.HandleFunc("DELETE /api/admin/users/{id}/ban", a.unban)
	mux.HandleFunc("GET /api/admin/groups", a.groups)
	mux.HandleFunc("PUT /api/admin/branding", a.setBranding)
	mux.HandleFunc("PUT /api/admin/branding/logo", a.setLogo)
	mux.HandleFunc("DELETE /api/admin/branding/logo", a.removeLogo)
	mux.HandleFunc("GET /api/branding/logo", a.logo)
	mux.HandleFunc("GET /api/admin/clients", a.listClients)
	mux.HandleFunc("POST /api/admin/clients", a.createClient)
	mux.HandleFunc("PUT /api/admin/clients/{id}", a.updateClient)
	mux.HandleFunc("DELETE /api/admin/clients/{id}", a.deleteClient)
	mux.HandleFunc("POST /api/admin/clients/{id}/secret", a.rotateClientSecret)
	mux.HandleFunc("DELETE /api/admin/clients/{id}/old-secret", a.endClientRotation)
	mux.HandleFunc("PUT /api/admin/users/{id}/groups/{group}", a.addToGroup)
	mux.HandleFunc("DELETE /api/admin/users/{id}/groups/{group}", a.removeFromGroup)
	mux.HandleFunc("GET /api/admin/invites", a.listInvites)
	mux.HandleFunc("POST /api/admin/invites", a.createInvite)
	mux.HandleFunc("DELETE /api/admin/invites/{id}", a.deleteInvite)
	mux.HandleFunc("GET /api/admin/audit", a.audit)
	mux.HandleFunc("POST /api/auth/external/{id}/start", a.startExternal)
	mux.HandleFunc("POST /api/auth/external/{id}/invite", a.startExternalInvite)
	mux.HandleFunc("GET "+auth.ExternalCallbackPath, a.externalCallback)
	mux.HandleFunc("POST /api/me/confirm", a.confirm)
	mux.HandleFunc("GET /api/me/identities", a.identities)
	mux.HandleFunc("POST /api/me/identities", a.link)
	mux.HandleFunc("DELETE /api/me/identities/{id}", a.unlink)
	mux.HandleFunc("GET /api/admin/providers", a.providers)
	mux.HandleFunc("POST /api/admin/providers", a.addProvider)
	mux.HandleFunc("DELETE /api/admin/providers/{id}", a.removeProvider)
	mux.HandleFunc("PUT /api/admin/providers/{id}/sign-in-off", a.providerSignIn(false))
	mux.HandleFunc("DELETE /api/admin/providers/{id}/sign-in-off", a.providerSignIn(true))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint", nil)
	})
	a.handler = a.protect(mux)
	return a
}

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
