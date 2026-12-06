package accountshttp

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/kipit-labs/kipitid/accounts"
)

func (s *Server[U]) startExternal(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Page string `json:"page"`
	}
	s.external(w, r, &b, func() (accounts.ExternalStart, error) {
		return s.svc.StartExternal(r.Context(), r.PathValue("id"), b.Page, s.SessionToken(r))
	})
}

func (s *Server[U]) startExternalInvite(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token    string `json:"token"`
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	s.external(w, r, &b, func() (accounts.ExternalStart, error) {
		return s.svc.StartExternalInvite(r.Context(), r.PathValue("id"), b.Token, b.Name, b.Username)
	})
}

// external starts a flow anyone may start, counted against the network.
func (s *Server[U]) external(w http.ResponseWriter, r *http.Request, body any, start func() (accounts.ExternalStart, error)) {
	if !s.counted(w, r) || !s.decode(w, r, body) {
		return
	}
	st, err := start()
	s.sendToProvider(w, r, st, err)
}

// sendToProvider answers with the provider's page to go to, the flow's state in the browser's cookie.
func (s *Server[U]) sendToProvider(w http.ResponseWriter, r *http.Request, st accounts.ExternalStart, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setCookie(w, externalCookie, st.State, externalTTL)
	writeJSON(w, http.StatusOK, st)
}

// link starts linking an identity to the signed-in account; a wrong password counts as a failed sign-in.
func (s *Server[U]) link(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Provider string `json:"provider"`
		Password string `json:"password"`
	}
	var st accounts.ExternalStart
	c := s.current(r)
	if s.checked(w, r, &b, func() (err error) {
		st, err = s.svc.StartLink(r.Context(), c.user, c.session, b.Provider, b.Password)
		return err
	}) {
		s.sendToProvider(w, r, st, nil)
	}
}

// confirm starts the signed-in account, which has no password, confirming it's them at one of its providers.
func (s *Server[U]) confirm(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Provider string `json:"provider"`
	}
	c := s.current(r)
	s.external(w, r, &b, func() (accounts.ExternalStart, error) {
		return s.svc.StartConfirm(r.Context(), c.user, c.session, b.Provider)
	})
}

// externalCallback is where providers send the browser back. It answers with a redirect: on to the next page once
// signed in or linked, back to the page the flow started from with ?external_error=<code> when it failed, or to
// the second step.
func (s *Server[U]) externalCallback(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !s.limiter.allow(r.Context(), ip) {
		http.Redirect(w, r, withError("/", ErrTooMany.Code), http.StatusSeeOther)
		return
	}
	state := s.cookie(r, externalCookie)
	s.setCookie(w, externalCookie, "", -1) // a flow is used once
	done, err := s.svc.FinishExternal(r.Context(), state, r.URL.Query())
	if errors.Is(err, accounts.ErrExternalExpired) { // a state that isn't this browser's flow
		s.limiter.fail(r.Context(), ip)
	} else {
		s.limiter.pass(r.Context(), ip)
	}
	switch {
	case s.waits(w, err):
		http.Redirect(w, r, done.Page, http.StatusSeeOther)
	case err != nil:
		http.Redirect(w, r, withError(done.Page, s.code(err)), http.StatusSeeOther)
	default:
		if done.Session != "" {
			s.startSession(w, r, done.User, done.Session)
		}
		http.Redirect(w, r, done.Next, http.StatusSeeOther)
	}
}

// code is err's code for the app to translate; one that isn't the person's to act on is logged.
func (s *Server[U]) code(err error) string {
	var ce *accounts.Error
	if errors.As(err, &ce) {
		return ce.Code
	}
	s.log.Error("external sign-in", "err", err)
	return "internal"
}

// withError adds the error code to page's query, keeping its fragment (an invite's token).
func withError(page, code string) string { return withQuery(page, "external_error", code) }

// withQuery sets key in page's query, keeping its fragment; a page that doesn't parse is "/".
func withQuery(page, key, value string) string {
	u, err := url.Parse(page)
	if err != nil {
		u = &url.URL{Path: "/"}
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *Server[U]) identities(w http.ResponseWriter, r *http.Request) {
	ids, err := s.svc.Identities(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, ids, err)
}

func (s *Server[U]) unlink(w http.ResponseWriter, r *http.Request) {
	var b passwordBody
	c := s.current(r)
	if s.checked(w, r, &b, func() error {
		return s.svc.Unlink(r.Context(), c.user, c.session, r.PathValue("id"), b.Password)
	}) {
		w.WriteHeader(http.StatusNoContent)
	}
}
