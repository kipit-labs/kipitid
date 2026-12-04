package accountshttp

import (
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// The admin's user management. Protect let only an admin past their second factor in; the service checks again.

func (s *Server[U]) users(w http.ResponseWriter, r *http.Request) {
	us, err := s.svc.Users(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, us, err)
}

// deleteUser deletes an account as its owner would (the app's DeleteUser); see accounts.Service.DeleteUser.
func (s *Server[U]) deleteUser(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.DeleteUser(r.Context(), s.current(r).user, r.PathValue("id")))
}

func (s *Server[U]) userSessions(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.UserSessions(r.Context(), s.current(r).user, r.PathValue("id"))
	s.reply(w, r, http.StatusOK, list, err)
}

func (s *Server[U]) revokeUserSessions(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.RevokeUserSessions(r.Context(), s.current(r).user, r.PathValue("id")))
}

func (s *Server[U]) revokeUserSession(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.RevokeUserSession(r.Context(), s.current(r).user, r.PathValue("id"), r.PathValue("sid")))
}

// passwordLink emails the user a link to choose a new password, or hands it to the admin when email is off.
func (s *Server[U]) passwordLink(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if !s.decode(w, r, &b) {
		return
	}
	link, sent, err := s.svc.PasswordLink(r.Context(), s.current(r).user, r.PathValue("id"))
	s.reply(w, r, http.StatusOK, struct {
		Link      string `json:"link,omitempty"`
		EmailSent bool   `json:"emailSent"`
	}{link, sent}, err)
}

// recoveryLink emails the user a link that removes their second factors, for whoever lost them all.
func (s *Server[U]) recoveryLink(w http.ResponseWriter, r *http.Request) {
	var b struct{}
	if s.decode(w, r, &b) {
		s.noContent(w, r, s.svc.RecoveryLink(r.Context(), s.current(r).user, r.PathValue("id")))
	}
}

func (s *Server[U]) ban(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Reason string `json:"reason"`
	}
	if s.decode(w, r, &b) {
		s.noContent(w, r, s.svc.Ban(r.Context(), s.current(r).user, r.PathValue("id"), b.Reason))
	}
}

func (s *Server[U]) unban(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.Unban(r.Context(), s.current(r).user, r.PathValue("id")))
}

func (s *Server[U]) groups(w http.ResponseWriter, r *http.Request) {
	gs, err := s.svc.AdminGroups(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, gs, err)
}

func (s *Server[U]) addToGroup(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.SetGroup(r.Context(), s.current(r).user, r.PathValue("id"), r.PathValue("group"), true))
}

func (s *Server[U]) removeFromGroup(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.SetGroup(r.Context(), s.current(r).user, r.PathValue("id"), r.PathValue("group"), false))
}

func (s *Server[U]) listInvites(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.ListInvites(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, list, err)
}

func (s *Server[U]) createInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email string `json:"email"`
		Send  bool   `json:"send"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	i, err := s.svc.CreateInvite(r.Context(), s.current(r).user, b.Email, b.Send)
	s.reply(w, r, http.StatusCreated, i, err)
}

func (s *Server[U]) deleteInvite(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.DeleteInvite(r.Context(), s.current(r).user, r.PathValue("id")))
}

// audit is a page of the security events, newest first, filtered by the query (see accounts.AuditQuery); ?before= an
// event ID continues it.
func (s *Server[U]) audit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	evs, err := s.svc.Audit(r.Context(), s.current(r).user, accounts.AuditQuery{Kinds: q.Get("kind"), Email: q.Get("email"),
		Actor: q.Get("actor"), IP: q.Get("ip"), From: q.Get("from"), To: q.Get("to"), Q: q.Get("q"), Before: q.Get("before")})
	s.reply(w, r, http.StatusOK, evs, err)
}
