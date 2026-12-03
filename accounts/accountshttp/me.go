package accountshttp

import (
	"net/http"
)

func (s *Server[U]) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.current(r).user)
}

func (s *Server[U]) updateMe(w http.ResponseWriter, r *http.Request) {
	u, err := s.o.UpdateMe(r.Context(), s.current(r).user, func(v any) error { return readJSON(w, r, v) })
	s.reply(w, r, http.StatusOK, u, err)
}

func (s *Server[U]) setUsername(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Username string `json:"username"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	u, err := s.svc.SetUsername(r.Context(), s.current(r).user, b.Username)
	s.reply(w, r, http.StatusOK, u, err)
}

// deleteMe deletes the account; wrong passwords count against the network like failed sign-ins.
func (s *Server[U]) deleteMe(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	c := s.current(r)
	if s.checked(w, r, &b, func() error { return s.svc.DeleteMe(r.Context(), c.user, c.session, b.Password) }) {
		s.setCookie(w, sessionCookie, "", -1)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server[U]) changePassword(w http.ResponseWriter, r *http.Request) {
	var b struct {
		CurrentPassword string `json:"currentPassword"`
		Password        string `json:"password"`
	}
	c := s.current(r)
	if s.checked(w, r, &b, func() error {
		return s.svc.ChangePassword(r.Context(), c.user, c.session, b.CurrentPassword, b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}

func (s *Server[U]) sessions(w http.ResponseWriter, r *http.Request) {
	c := s.current(r)
	list, err := s.svc.Sessions(r.Context(), c.user, c.session)
	s.reply(w, r, http.StatusOK, list, err)
}

func (s *Server[U]) revokeSession(w http.ResponseWriter, r *http.Request) {
	c := s.current(r)
	s.noContent(w, r, s.svc.RevokeSession(r.Context(), c.user, c.session, r.PathValue("id")))
}

func (s *Server[U]) revokeOtherSessions(w http.ResponseWriter, r *http.Request) {
	c := s.current(r)
	s.noContent(w, r, s.svc.RevokeOtherSessions(r.Context(), c.user, c.session))
}
