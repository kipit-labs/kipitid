package http

import (
	"io"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

func (a *API) users(w http.ResponseWriter, r *http.Request) {
	us, err := a.auth.Users(r.Context(), user(r))
	reply(a, w, http.StatusOK, us, err)
}

// passwordLink emails the user a link to choose a new password, or hands it to the admin when email is off.
func (a *API) passwordLink(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if !decode(w, r, &b) {
		return
	}
	link, sent, err := a.auth.PasswordLink(r.Context(), user(r), r.PathValue("id"))
	reply(a, w, http.StatusOK, struct {
		Link      string `json:"link,omitempty"`
		EmailSent bool   `json:"emailSent"`
	}{link, sent}, err)
}

// recoveryLink emails the user a link that removes their second factors, for whoever lost them all.
func (a *API) recoveryLink(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if decode(w, r, &b) {
		noContent(a, w, a.auth.RecoveryLink(r.Context(), user(r), r.PathValue("id")))
	}
}

func (a *API) ban(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Reason string `json:"reason"`
	}
	if decode(w, r, &b) {
		noContent(a, w, a.auth.Ban(r.Context(), user(r), r.PathValue("id"), b.Reason))
	}
}

func (a *API) unban(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.Unban(r.Context(), user(r), r.PathValue("id")))
}

func (a *API) groups(w http.ResponseWriter, r *http.Request) {
	gs, err := a.auth.AdminGroups(r.Context(), user(r))
	reply(a, w, http.StatusOK, gs, err)
}

func (a *API) addToGroup(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.SetGroup(r.Context(), user(r), r.PathValue("id"), r.PathValue("group"), true))
}

func (a *API) removeFromGroup(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.SetGroup(r.Context(), user(r), r.PathValue("id"), r.PathValue("group"), false))
}

func (a *API) listInvites(w http.ResponseWriter, r *http.Request) {
	list, err := a.auth.ListInvites(r.Context(), user(r))
	reply(a, w, http.StatusOK, list, err)
}

func (a *API) createInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email string `json:"email"`
		Send  bool   `json:"send"`
	}
	if !decode(w, r, &b) {
		return
	}
	i, err := a.auth.CreateInvite(r.Context(), user(r), b.Email, b.Send)
	reply(a, w, http.StatusCreated, i, err)
}

func (a *API) deleteInvite(w http.ResponseWriter, r *http.Request) {
	noContent(a, w, a.auth.DeleteInvite(r.Context(), user(r), r.PathValue("id")))
}

// audit is a page of the security events, newest first, filtered by the query (see auth.AuditQuery); ?before= an
// event ID continues it.
func (a *API) audit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	evs, err := a.auth.Audit(r.Context(), user(r), auth.AuditQuery{Kinds: q.Get("kind"), Email: q.Get("email"), Actor: q.Get("actor"),
		IP: q.Get("ip"), From: q.Get("from"), To: q.Get("to"), Q: q.Get("q"), Before: q.Get("before")})
	reply(a, w, http.StatusOK, evs, err)
}

func (a *API) setBranding(w http.ResponseWriter, r *http.Request) {
	var b domain.Branding
	if !decode(w, r, &b) {
		return
	}
	b, err := a.auth.SetBranding(r.Context(), user(r), b)
	reply(a, w, http.StatusOK, b, err)
}

// setLogo takes the logo as the request's body, an image file.
func (a *API) setLogo(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, auth.MaxLogoBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "the body could not be read", nil)
		return
	}
	b, err := a.auth.SetLogo(r.Context(), user(r), data)
	reply(a, w, http.StatusOK, b, err)
}

func (a *API) removeLogo(w http.ResponseWriter, r *http.Request) {
	b, err := a.auth.RemoveLogo(r.Context(), user(r))
	reply(a, w, http.StatusOK, b, err)
}

// logo serves the instance's logo, for anyone: a URL carrying its hash (?v=) never changes, so browsers keep it.
func (a *API) logo(w http.ResponseWriter, r *http.Request) {
	logo, hash, err := a.auth.Logo(r.Context())
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if v := r.URL.Query().Get("v"); v != "" && v == hash {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	_, _ = w.Write(logo)
}
