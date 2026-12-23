// Package socialhttp serves the social routes every app shares, with the
// JSON types of social. Sessions and the error JSON stay the app's (Options).
package socialhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/kipit-labs/kipitid/social"
)

type Options struct {
	// CurrentUser returns the signed-in user's id; ok is false when signed out.
	CurrentUser func(r *http.Request) (id string, ok bool)
	// WriteError answers with the app's error JSON. Errors are social's
	// (*social.Error and its kinds) or what the app's own code returned.
	WriteError func(w http.ResponseWriter, r *http.Request, err error)
	// Picture is a person's picture of that version (social.Person.Picture), a
	// JPEG: client.Puller's. nil when the app has none.
	Picture func(ctx context.Context, id, version string) ([]byte, error)
}

// ItemFunc resolves an app's item by its id; social.ErrNotFound when there
// is none.
type ItemFunc func(ctx context.Context, id string) (social.Item, error)

// PictureRoute is the one of Routes that ServePicture answers.
const PictureRoute = "GET /api/social/people/{id}/picture"

// Routes are what Mount serves, as "METHOD /path" patterns.
var Routes = []string{
	"GET /api/social/connections",
	"GET /api/social/people/{id}",
	PictureRoute,
	"PUT /api/social/friends/{id}",
	"DELETE /api/social/friends/{id}",
	"GET /api/social/blocks",
	"PUT /api/social/blocks/{id}",
	"DELETE /api/social/blocks/{id}",
}

// ItemRoutes are what MountItems serves under pattern.
func ItemRoutes(pattern string) []string {
	return []string{
		"PUT " + pattern + "/kudos",
		"DELETE " + pattern + "/kudos",
		"GET " + pattern + "/comments",
		"POST " + pattern + "/comments",
		"DELETE " + pattern + "/comments/{commentId}",
	}
}

// Public reports whether a route of Routes or ItemRoutes answers signed
// out (a profile, an item's comments); the others need a session.
func Public(route string) bool {
	return route == "GET /api/social/people/{id}" || strings.HasPrefix(route, "GET ") && strings.HasSuffix(route, "/comments")
}

// Service is what Mount serves: a *social.Service, or one whose friend actions go elsewhere, such as kipitid's
// client.Friends for an app connected to kipitid. An app's main picks one, its handlers take either.
type Service interface {
	Connections(ctx context.Context, viewerID string) (social.Connections, error)
	Profile(ctx context.Context, viewerID, id string) (social.Profile, error)
	AddFriend(ctx context.Context, viewerID, otherID string) (social.Relation, error)
	RemoveFriend(ctx context.Context, viewerID, otherID string) error
	Blocks(ctx context.Context, viewerID string) ([]social.Person, error)
	Block(ctx context.Context, viewerID, otherID string) error
	Unblock(ctx context.Context, viewerID, otherID string) error
}

// Mount serves Routes. Signed out, only a public profile answers.
func Mount(mux *http.ServeMux, svc Service, o Options) {
	handlers := map[string]http.HandlerFunc{
		"GET /api/social/connections": func(w http.ResponseWriter, r *http.Request) {
			c, err := svc.Connections(r.Context(), o.viewer(r))
			o.reply(w, r, http.StatusOK, c, err)
		},
		"GET /api/social/people/{id}": func(w http.ResponseWriter, r *http.Request) {
			p, err := svc.Profile(r.Context(), o.viewer(r), r.PathValue("id"))
			o.reply(w, r, http.StatusOK, p, err)
		},
		PictureRoute: o.ServePicture,
		"PUT /api/social/friends/{id}": func(w http.ResponseWriter, r *http.Request) {
			rel, err := svc.AddFriend(r.Context(), o.viewer(r), r.PathValue("id"))
			o.reply(w, r, http.StatusOK, social.RelationReply{Relation: rel}, err)
		},
		"DELETE /api/social/friends/{id}": func(w http.ResponseWriter, r *http.Request) {
			o.noContent(w, r, svc.RemoveFriend(r.Context(), o.viewer(r), r.PathValue("id")))
		},
		"GET /api/social/blocks": func(w http.ResponseWriter, r *http.Request) {
			ps, err := svc.Blocks(r.Context(), o.viewer(r))
			o.reply(w, r, http.StatusOK, ps, err)
		},
		"PUT /api/social/blocks/{id}": func(w http.ResponseWriter, r *http.Request) {
			o.noContent(w, r, svc.Block(r.Context(), o.viewer(r), r.PathValue("id")))
		},
		"DELETE /api/social/blocks/{id}": func(w http.ResponseWriter, r *http.Request) {
			o.noContent(w, r, svc.Unblock(r.Context(), o.viewer(r), r.PathValue("id")))
		},
	}
	for _, route := range Routes {
		mux.HandleFunc(route, handlers[route])
	}
}

// itemHandler answers for a resolved item.
type itemHandler func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item)

// MountItems serves ItemRoutes(pattern) under the app's item route, a
// pattern ending in {id} such as /api/hikes/{id}. Signed out, comments of an
// item that shows can be read.
func MountItems(mux *http.ServeMux, pattern string, in *social.Interactions, item ItemFunc, o Options) {
	routes := ItemRoutes(pattern)
	handlers := map[string]itemHandler{
		routes[0]: func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
			o.noContent(w, r, in.SetKudos(r.Context(), viewer, it, true))
		},
		routes[1]: func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
			o.noContent(w, r, in.SetKudos(r.Context(), viewer, it, false))
		},
		routes[2]: func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
			cs, err := in.Comments(r.Context(), viewer, it)
			o.reply(w, r, http.StatusOK, cs, err)
		},
		routes[3]: func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
			var body social.CommentRequest
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&body); err != nil {
				e := *social.ErrBody
				e.Msg += ": " + err.Error()
				o.WriteError(w, r, &e)
				return
			}
			c, err := in.Comment(r.Context(), viewer, it, body.Body)
			o.reply(w, r, http.StatusCreated, c, err)
		},
		routes[4]: func(w http.ResponseWriter, r *http.Request, viewer string, it social.Item) {
			o.noContent(w, r, in.DeleteComment(r.Context(), viewer, it, r.PathValue("commentId")))
		},
	}
	for _, route := range routes {
		f := handlers[route]
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			viewer := o.viewer(r)
			// A signed-out write is refused before the item is looked up, so it
			// tells nothing about which items exist.
			if viewer == "" && r.Method != http.MethodGet {
				o.WriteError(w, r, social.ErrUnauthorized)
				return
			}
			it, err := item(r.Context(), r.PathValue("id"))
			if err != nil {
				o.WriteError(w, r, err)
				return
			}
			f(w, r, viewer, it)
		})
	}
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

// ServePicture answers PictureRoute: the version ?v= of a person's picture, to
// the signed-in. Its address changes with it, so the browser may keep it. Mount
// serves it; an app that mounts nothing else registers it alone.
func (o Options) ServePicture(w http.ResponseWriter, r *http.Request) {
	err := social.ErrUnauthorized
	var jpeg []byte
	if o.viewer(r) != "" {
		if err = social.ErrNotFound; o.Picture != nil && r.FormValue("v") != "" {
			jpeg, err = o.Picture(r.Context(), r.PathValue("id"), r.FormValue("v"))
		}
	}
	if err != nil {
		o.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	_, _ = w.Write(jpeg)
}

func (o Options) reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		o.WriteError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (o Options) noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		o.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
