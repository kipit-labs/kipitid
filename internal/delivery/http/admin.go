package http

import (
	"net/http"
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

// audit is a page of the security events, newest first; ?before= an event ID continues it.
func (a *API) audit(w http.ResponseWriter, r *http.Request) {
	evs, err := a.auth.Audit(r.Context(), user(r), r.URL.Query().Get("before"))
	reply(a, w, http.StatusOK, evs, err)
}
