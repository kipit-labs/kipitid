package http

import (
	"io"
	"net/http"

	"github.com/kipit-labs/kipitid/internal/usecase/auth"
)

// setPicture takes the signed-in person's picture as the request's body, an image file.
func (a *API) setPicture(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, auth.MaxPictureBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "the body could not be read", nil)
		return
	}
	me, err := a.auth.SetPicture(r.Context(), a.user(r), data)
	reply(a, w, http.StatusOK, me, err)
}

func (a *API) removePicture(w http.ResponseWriter, r *http.Request) {
	me, err := a.auth.RemovePicture(r.Context(), a.user(r))
	reply(a, w, http.StatusOK, me, err)
}

// myPicture is the signed-in person's own, at ?v=<version>.
func (a *API) myPicture(w http.ResponseWriter, r *http.Request) {
	data, err := a.auth.Picture(r.Context(), a.user(r).ID, r.URL.Query().Get("v"))
	a.sendPicture(w, data, err, "private, max-age=31536000, immutable")
}

// pictureOf is anyone's, at ?v=<version>, for an admin.
func (a *API) pictureOf(w http.ResponseWriter, r *http.Request) {
	data, err := a.auth.Picture(r.Context(), r.PathValue("id"), r.URL.Query().Get("v"))
	a.sendPicture(w, data, err, "private, max-age=31536000, immutable")
}

func (a *API) removePictureOf(w http.ResponseWriter, r *http.Request) {
	if err := a.auth.RemovePictureOf(r.Context(), a.user(r), r.PathValue("id")); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// publicPicture is the one the picture claim names. Browsers keep it a minute and shared caches never, so that one
// removed is gone.
func (a *API) publicPicture(w http.ResponseWriter, r *http.Request) {
	data, err := a.auth.PublicPicture(r.Context(), r.PathValue("token"))
	a.sendPicture(w, data, err, "private, max-age=60")
}

func (a *API) sendPicture(w http.ResponseWriter, data []byte, err error, cache string) {
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", cache)
	_, _ = w.Write(data)
}
