package http

import (
	"io"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

func (a *API) setBranding(w http.ResponseWriter, r *http.Request) {
	var b domain.Branding
	if !decode(w, r, &b) {
		return
	}
	b, err := a.auth.SetBranding(r.Context(), a.user(r), b)
	reply(a, w, http.StatusOK, b, err)
}

// setLogo takes the logo as the request's body, an image file.
func (a *API) setLogo(w http.ResponseWriter, r *http.Request) {
	data, ok := logoBody(w, r)
	if !ok {
		return
	}
	b, err := a.auth.SetLogo(r.Context(), a.user(r), data)
	reply(a, w, http.StatusOK, b, err)
}

// logoBody reads a logo's file, a byte over the limit at most: the use case refuses that.
func logoBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	data, err := io.ReadAll(io.LimitReader(r.Body, auth.MaxLogoBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "the body could not be read", nil)
	}
	return data, err == nil
}

func (a *API) removeLogo(w http.ResponseWriter, r *http.Request) {
	b, err := a.auth.RemoveLogo(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, b, err)
}

// logo serves the instance's logo, for anyone.
func (a *API) logo(w http.ResponseWriter, r *http.Request) {
	logo, hash, err := a.auth.Logo(r.Context())
	a.sendLogo(w, r, logo, hash, "public", err)
}

// sendLogo answers with a logo: a URL carrying its hash (?v=) never changes, so browsers keep it, and shared caches
// too when scope is "public".
func (a *API) sendLogo(w http.ResponseWriter, r *http.Request, logo []byte, hash, scope string, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if v := r.URL.Query().Get("v"); v != "" && v == hash {
		w.Header().Set("Cache-Control", scope+", max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	_, _ = w.Write(logo)
}
