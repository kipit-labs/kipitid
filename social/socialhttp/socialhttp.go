// Package socialhttp serves the social routes every app shares, with the
// JSON types of social. Sessions and the error JSON stay the app's (Options).
package socialhttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/kipit-labs/kipitid/social"
)

type Options struct {
	// CurrentUser returns the signed-in user's id; ok is false when signed out.
	CurrentUser func(r *http.Request) (id string, ok bool)
	// WriteError answers with the app's error JSON. Errors are social's
	// (*social.Error and its kinds) or what the app's own code returned.
	WriteError func(w http.ResponseWriter, err error)
}

// ItemFunc resolves an app's item by its id; social.ErrNotFound when there
// is none.
type ItemFunc func(ctx context.Context, id string) (social.Item, error)

// Mount serves the friend routes under /api/social. Signed out, only a
// public profile answers.
func Mount(mux *http.ServeMux, svc *social.Service, o Options) {
	mux.HandleFunc("GET /api/social/connections", func(w http.ResponseWriter, r *http.Request) {
		c, err := svc.Connections(r.Context(), o.viewer(r))
		o.reply(w, http.StatusOK, c, err)
	})
	mux.HandleFunc("GET /api/social/people/{id}", func(w http.ResponseWriter, r *http.Request) {
		p, err := svc.Profile(r.Context(), o.viewer(r), r.PathValue("id"))
		o.reply(w, http.StatusOK, p, err)
	})
	mux.HandleFunc("PUT /api/social/friends/{id}", func(w http.ResponseWriter, r *http.Request) {
		rel, err := svc.AddFriend(r.Context(), o.viewer(r), r.PathValue("id"))
		o.reply(w, http.StatusOK, social.RelationReply{Relation: rel}, err)
	})
	mux.HandleFunc("DELETE /api/social/friends/{id}", func(w http.ResponseWriter, r *http.Request) {
		o.noContent(w, svc.RemoveFriend(r.Context(), o.viewer(r), r.PathValue("id")))
	})
}

// MountItems serves kudos and comments under the app's item route, a
// pattern ending in {id} such as /api/hikes/{id}. Signed out, comments of an
// item that shows can be read.
func MountItems(mux *http.ServeMux, pattern string, in *social.Interactions, item ItemFunc, o Options) {
	// handle resolves the item first: an unknown one answers as ItemFunc says.
	handle := func(route string, f func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item)) {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			it, err := item(r.Context(), r.PathValue("id"))
			if err != nil {
				o.WriteError(w, err)
				return
			}
			f(w, r, o.viewer(r), it)
		})
	}
	handle("PUT "+pattern+"/kudos", func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
		o.noContent(w, in.SetKudos(r.Context(), viewer, it, true))
	})
	handle("DELETE "+pattern+"/kudos", func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
		o.noContent(w, in.SetKudos(r.Context(), viewer, it, false))
	})
	handle("GET "+pattern+"/comments", func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
		cs, err := in.Comments(r.Context(), viewer, it)
		o.reply(w, http.StatusOK, cs, err)
	})
	handle("POST "+pattern+"/comments", func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
		var body social.CommentRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			o.WriteError(w, social.ErrBody)
			return
		}
		c, err := in.Comment(r.Context(), viewer, it, body.Body)
		o.reply(w, http.StatusCreated, c, err)
	})
	handle("DELETE "+pattern+"/comments/{commentId}", func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
		o.noContent(w, in.DeleteComment(r.Context(), viewer, it, r.PathValue("commentId")))
	})
}

// viewer is the signed-in user's id, "" when signed out: the services refuse
// a write without one.
func (o Options) viewer(r *http.Request) string {
	id, ok := o.CurrentUser(r)
	if !ok {
		return ""
	}
	return id
}

func (o Options) reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		o.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (o Options) noContent(w http.ResponseWriter, err error) {
	if err != nil {
		o.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
