package accountshttp

import "net/http"

// Connecting the app to kipitid from its admin pages: the admin names kipitid, approves the app there, and kipitid
// sends the browser back to ConnectedPath, which lands on the admin page the flow started from.

func (s *Server[U]) kipitidLink(w http.ResponseWriter, r *http.Request) {
	l, err := s.svc.KipitidLink(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, l, err)
}

func (s *Server[U]) connect(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Issuer string `json:"issuer"`
		Page   string `json:"page"`
	}
	if !s.decode(w, r, &b) {
		return
	}
	c := s.current(r)
	to, err := s.svc.StartConnect(r.Context(), c.user, c.session, b.Issuer, b.Page)
	s.reply(w, r, http.StatusOK, struct {
		Redirect string `json:"redirect"`
	}{to}, err)
}

func (s *Server[U]) disconnect(w http.ResponseWriter, r *http.Request) {
	c := s.current(r)
	s.noContent(w, r, s.svc.Disconnect(r.Context(), c.user, c.session))
}

// connected is kipitid's answer: back to the admin page with ?kipitid=connected, or ?kipitid_error=<code>.
func (s *Server[U]) connected(w http.ResponseWriter, r *http.Request) {
	c := s.current(r)
	page, err := s.svc.FinishConnect(r.Context(), c.user, c.session, r.URL.Query())
	key, value := "kipitid", "connected"
	if err != nil {
		key, value = "kipitid_error", s.code(err)
	}
	http.Redirect(w, r, withQuery(page, key, value), http.StatusSeeOther)
}
