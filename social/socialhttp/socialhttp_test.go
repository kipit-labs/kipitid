package socialhttp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"
	"github.com/kipit-labs/kipitid/social/socialtest"
)

// opts stands in for an app: the session is the X-User header, errors are
// {code} with the kind's status, and say which request failed when internal.
var opts = socialhttp.Options{
	CurrentUser: func(r *http.Request) (string, bool) {
		id := r.Header.Get("X-User")
		return id, id != ""
	},
	WriteError: func(w http.ResponseWriter, r *http.Request, err error) {
		code, status := "internal", http.StatusInternalServerError
		var se *social.Error
		switch {
		case errors.As(err, &se) && se.Code == social.CodeInvalidBody:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": se.Code, "error": se.Msg})
			return
		case errors.As(err, &se):
			code, status = se.Code, http.StatusBadRequest
		case errors.Is(err, social.ErrNotFound):
			code, status = "not_found", http.StatusNotFound
		case errors.Is(err, social.ErrUnauthorized):
			code, status = "unauthorized", http.StatusUnauthorized
		}
		w.WriteHeader(status)
		if status == http.StatusInternalServerError {
			code += `","at":"` + r.Method + " " + r.URL.Path
		}
		_, _ = w.Write([]byte(`{"code":"` + code + `"}` + "\n"))
	},
}

type world struct {
	mux                    *http.ServeMux
	repo                   *socialtest.Fake
	ana, bo, cy            string
	item, publicItem, bomb string
}

func newWorld(t *testing.T) world {
	t.Helper()
	f := socialtest.NewFake()
	w := world{mux: http.NewServeMux(), repo: f, ana: f.AddPerson("Ana", social.VisibilityFriends),
		bo: f.AddPerson("Bo", social.VisibilityFriends), cy: f.AddPerson("Cy", social.VisibilityPublic)}
	w.item, w.publicItem, w.bomb = f.AddItem(w.ana), f.AddItem(w.ana), "bomb"
	items := map[string]social.Item{
		w.item:       {ID: w.item, OwnerID: w.ana},
		w.publicItem: {ID: w.publicItem, OwnerID: w.ana, Visibility: social.VisibilityPublic},
	}
	svc := social.NewService(f, time.Now)
	socialhttp.Mount(w.mux, svc, opts)
	socialhttp.MountItems(w.mux, "/api/hikes/{id}", social.NewInteractions(svc, f), func(_ context.Context, id string) (social.Item, error) {
		if id == w.bomb {
			return social.Item{}, errors.New("database down")
		}
		it, ok := items[id]
		if !ok {
			return social.Item{}, social.ErrNotFound
		}
		return it, nil
	}, opts)
	return w
}

func (w world) do(t *testing.T, method, path, user, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		r.Header.Set("X-User", user)
	}
	rec := httptest.NewRecorder()
	w.mux.ServeHTTP(rec, r)
	return rec
}

type call struct {
	name             string
	method, path, by string
	body             string
	status           int
	want             string // the whole body, or a part of it after "~"
}

func (w world) run(t *testing.T, calls []call) {
	t.Helper()
	for _, c := range calls {
		rec := w.do(t, c.method, c.path, c.by, c.body)
		body := rec.Body.String()
		ok := body == c.want
		if part, found := strings.CutPrefix(c.want, "~"); found {
			ok = strings.Contains(body, part)
		}
		if rec.Code != c.status || !ok {
			t.Errorf("%s: %s %s = %d %s; want %d %s", c.name, c.method, c.path, rec.Code, body, c.status, c.want)
		}
		if c.status == http.StatusOK && rec.Header().Get("Content-Type") != "application/json" && !strings.Contains(c.path, "/picture") {
			t.Errorf("%s: Content-Type %q", c.name, rec.Header().Get("Content-Type"))
		}
	}
}

// A request accepted from the other side makes friends; a profile never
// shows more than a name, and whether they joined the app when the store says;
// signed out, only what is public is found.
func TestFriends(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.ana, w.bo, w.cy
	w.repo.SetJoined(b, true)
	w.repo.SetJoined(c, false)
	person := func(id, name string) string { return `{"id":"` + id + `","name":"` + name + `"}` }
	w.run(t, []call{
		{"befriend yourself", "PUT", "/api/social/friends/" + a, a, "", 400, `{"code":"self_friend"}` + "\n"},
		{"befriend nobody", "PUT", "/api/social/friends/nobody", a, "", 404, `{"code":"not_found"}` + "\n"},
		{"signed out", "PUT", "/api/social/friends/" + b, "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"ask", "PUT", "/api/social/friends/" + b, a, "", 200, `{"relation":"outgoing"}` + "\n"},
		{"asked", "GET", "/api/social/people/" + a, b, "", 200,
			`{"user":` + person(a, "Ana") + `,"visibility":"friends","relation":"incoming","canView":false}` + "\n"},
		{"accept", "PUT", "/api/social/friends/" + a, b, "", 200, `{"relation":"friends"}` + "\n"},
		{"cy asks ana", "PUT", "/api/social/friends/" + a, c, "", 200, `{"relation":"outgoing"}` + "\n"},
		{"connections", "GET", "/api/social/connections", a, "", 200,
			`{"friends":[{"id":"` + b + `","name":"Bo","joined":true}],"incoming":[{"id":"` + c + `","name":"Cy","joined":false}],"outgoing":[]}` + "\n"},
		{"connections signed out", "GET", "/api/social/connections", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"friend's profile", "GET", "/api/social/people/" + a, b, "", 200, `~"relation":"friends","canView":true}`},
		{"public profile signed out", "GET", "/api/social/people/" + c, "", "", 200, `~"relation":"none","canView":true}`},
		{"friends-only profile signed out", "GET", "/api/social/people/" + a, "", "", 404, `{"code":"not_found"}` + "\n"},
		{"decline", "DELETE", "/api/social/friends/" + c, a, "", 204, ""},
		{"decline twice", "DELETE", "/api/social/friends/" + c, a, "", 404, `{"code":"not_found"}` + "\n"},
		{"remove signed out", "DELETE", "/api/social/friends/" + b, "", "", 401, `{"code":"unauthorized"}` + "\n"},
	})
}

// Kudos and comments on the app's items, for whoever may see the item.
func TestItems(t *testing.T) {
	w := newWorld(t)
	hike, public := "/api/hikes/"+w.item, "/api/hikes/"+w.publicItem
	w.run(t, []call{
		{"stranger's kudos", "PUT", hike + "/kudos", w.cy, "", 404, `{"code":"not_found"}` + "\n"},
		{"signed-out kudos", "PUT", public + "/kudos", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"unknown item", "PUT", "/api/hikes/nothing/kudos", w.ana, "", 404, `{"code":"not_found"}` + "\n"},
		{"failing item", "GET", "/api/hikes/bomb/comments", w.ana, "", 500, `{"code":"internal","at":"GET /api/hikes/bomb/comments"}` + "\n"},
		{"signed-out kudos on nothing", "PUT", "/api/hikes/nothing/kudos", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"signed-out kudos back on nothing", "DELETE", "/api/hikes/nothing/kudos", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"signed-out comment on nothing", "POST", "/api/hikes/nothing/comments", "", `{"body":"hi"}`, 401, `{"code":"unauthorized"}` + "\n"},
		{"signed-out delete on nothing", "DELETE", "/api/hikes/nothing/comments/1", "", "", 401, `{"code":"unauthorized"}` + "\n"},
		{"signed-out read of nothing", "GET", "/api/hikes/nothing/comments", "", "", 404, `{"code":"not_found"}` + "\n"},
		{"kudos", "PUT", public + "/kudos", w.cy, "", 204, ""},
		{"kudos back", "DELETE", public + "/kudos", w.cy, "", 204, ""},
		{"blank comment", "POST", public + "/comments", w.cy, `{"body":"  "}`, 400, `{"code":"comment_empty"}` + "\n"},
		{"unknown field", "POST", public + "/comments", w.cy, `{"text":"hi"}`, 400,
			`{"code":"invalid_body","error":"invalid JSON body: json: unknown field \"text\""}` + "\n"},
		{"comment", "POST", public + "/comments", w.cy, `{"body":" Nice "}`, 201, `~"author":{"id":"` + w.cy + `","name":"Cy"},"body":"Nice"`},
		{"read signed out", "GET", public + "/comments", "", "", 200, `~"body":"Nice"`},
		{"read a hidden item's", "GET", hike + "/comments", w.cy, "", 404, `{"code":"not_found"}` + "\n"},
		{"empty comments", "GET", hike + "/comments", w.ana, "", 200, "[]\n"},
	})

	var cs []social.Comment
	if err := json.Unmarshal(w.do(t, "GET", public+"/comments", "", "").Body.Bytes(), &cs); err != nil || len(cs) != 1 {
		t.Fatalf("comments = %+v, %v", cs, err)
	}
	w.run(t, []call{
		{"delete someone else's", "DELETE", public + "/comments/" + cs[0].ID, w.bo, "", 404, `{"code":"not_found"}` + "\n"},
		{"owner deletes it", "DELETE", public + "/comments/" + cs[0].ID, w.ana, "", 204, ""},
	})
}

// The exported route lists are exactly what Mount and MountItems serve, for
// apps that register each route behind their own middleware.
func TestRoutes(t *testing.T) {
	w := newWorld(t)
	routes := slices.Concat(socialhttp.Routes, socialhttp.ItemRoutes("/api/hikes/{id}"))
	if len(routes) != 13 {
		t.Fatalf("%d routes: %v", len(routes), routes)
	}
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		path = strings.NewReplacer("{id}", "x", "{commentId}", "y").Replace(path)
		if _, pattern := w.mux.Handler(httptest.NewRequest(method, path, nil)); pattern != route {
			t.Errorf("%s is served by %q", route, pattern)
		}
		// Signed out, only a profile and an item's comments can be read.
		want := route == "GET /api/social/people/{id}" || route == "GET /api/hikes/{id}/comments"
		if got := socialhttp.Public(route); got != want {
			t.Errorf("Public(%s) = %v, want %v", route, got, want)
		}
	}
}

// forwarding is an app connected to kipitid (kipitid's client.Friends): the reads are social.Service's over the
// app's copy, the friend actions go elsewhere, here a list.
type forwarding struct {
	*social.Service
	sent []string
}

func (f *forwarding) AddFriend(_ context.Context, viewer, other string) (social.Relation, error) {
	f.sent = append(f.sent, "add "+viewer+" "+other)
	return social.RelationOutgoing, nil
}

func (f *forwarding) RemoveFriend(_ context.Context, viewer, other string) error {
	f.sent = append(f.sent, "remove "+viewer+" "+other)
	return nil
}

// Mount serves any Service, so an app's handlers are the same whether its friend actions run here or go to kipitid.
func TestMountForwarding(t *testing.T) {
	f := socialtest.NewFake()
	ana, bo := f.AddPerson("Ana", social.VisibilityFriends), f.AddPerson("Bo", social.VisibilityFriends)
	svc := &forwarding{Service: social.NewService(f, time.Now)}
	w := world{mux: http.NewServeMux()}
	socialhttp.Mount(w.mux, svc, opts)
	w.run(t, []call{
		{"ask", "PUT", "/api/social/friends/" + bo, ana, "", 200, `{"relation":"outgoing"}` + "\n"},
		{"remove", "DELETE", "/api/social/friends/" + bo, ana, "", 204, ""},
		{"connections, from the copy", "GET", "/api/social/connections", ana, "", 200, `{"friends":[],"incoming":[],"outgoing":[]}` + "\n"},
	})
	if want := []string{"add " + ana + " " + bo, "remove " + ana + " " + bo}; !slices.Equal(svc.sent, want) {
		t.Errorf("sent %v, want %v", svc.sent, want)
	}
}
