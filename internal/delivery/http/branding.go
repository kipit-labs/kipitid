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
	data, err := io.ReadAll(io.LimitReader(r.Body, auth.MaxLogoBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "the body could not be read", nil)
		return
	}
	b, err := a.auth.SetLogo(r.Context(), a.user(r), data)
	reply(a, w, http.StatusOK, b, err)
}

func (a *API) removeLogo(w http.ResponseWriter, r *http.Request) {
	b, err := a.auth.RemoveLogo(r.Context(), a.user(r))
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
