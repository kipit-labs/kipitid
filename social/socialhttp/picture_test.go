package socialhttp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kipit-labs/kipitid/social"
	"github.com/kipit-labs/kipitid/social/socialhttp"
)

// A person's picture is for the signed-in, and only the version they have.
func TestPicture(t *testing.T) {
	w := newWorld(t)
	path := "/api/social/people/" + w.bo + "/picture?v=v1"
	w.run(t, []call{{"an app without pictures", "GET", path, w.ana, "", 404, "~not_found"}})

	o := opts
	o.Picture = func(_ context.Context, id, version string) ([]byte, error) {
		if id != w.bo || version != "v1" {
			return nil, social.ErrNotFound
		}
		return []byte("jpeg"), nil
	}
	w.mux = http.NewServeMux()
	socialhttp.Mount(w.mux, nil, o)
	w.run(t, []call{
		{"theirs", "GET", path, w.ana, "", 200, "jpeg"},
		{"signed out", "GET", path, "", "", 401, "~unauthorized"},
		{"an old one", "GET", "/api/social/people/" + w.bo + "/picture?v=v0", w.ana, "", 404, "~not_found"},
		{"no version", "GET", "/api/social/people/" + w.bo + "/picture", w.ana, "", 404, "~not_found"},
	})
	h := func(user string) http.Header {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("X-User", user)
		rec := httptest.NewRecorder()
		w.mux.ServeHTTP(rec, r)
		return rec.Header()
	}
	if got := h(w.ana); got.Get("Content-Type") != "image/jpeg" || got.Get("X-Content-Type-Options") != "nosniff" ||
		got.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Errorf("headers %v", got)
	}
	if got := h(""); got.Get("Cache-Control") != "" {
		t.Errorf("a refusal is kept: %v", got)
	}
}
