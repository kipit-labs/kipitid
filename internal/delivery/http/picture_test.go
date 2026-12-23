package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// bucket is a domain.PictureStore in memory, for one test's requests in turn.
type bucket map[string][]byte

func (b bucket) Put(_ context.Context, name string, jpeg []byte) error {
	b[name] = jpeg
	return nil
}

func (b bucket) Get(_ context.Context, name string) ([]byte, error) {
	if data, ok := b[name]; ok {
		return data, nil
	}
	return nil, domain.ErrNotFound
}

func (b bucket) Delete(_ context.Context, name string) error {
	delete(b, name)
	return nil
}

// The account page's upload, the picture as its owner and as whoever has its address read it, and its removal.
func TestPictureRoutes(t *testing.T) {
	a := newAPI(t, config.Config{S3: &config.S3{}}, nil)
	me := setUp(t, a)
	var file bytes.Buffer
	if err := png.Encode(&file, image.NewGray(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	put := func(cookie, body string) *httptest.ResponseRecorder {
		return do(a, req{method: "PUT", path: "/api/me/picture", body: body, cookie: cookie, header: map[string]string{"Content-Type": "image/png"}})
	}
	want(t, "signed out", put("", file.String()), http.StatusUnauthorized, "signed_out")
	want(t, "not an image", put(me, "<svg/>"), http.StatusBadRequest, "invalid_picture")
	want(t, "too large", put(me, strings.Repeat("x", 1<<20+1)), http.StatusBadRequest, "picture_too_large")
	broken := httptest.NewRequest("PUT", "/api/me/picture", iotest.ErrReader(errors.New("connection reset")))
	broken.AddCookie(&http.Cookie{Name: sessionCookie, Value: me})
	w := httptest.NewRecorder()
	a.ServeHTTP(w, broken)
	want(t, "a broken upload", w, http.StatusBadRequest, "invalid_body")

	w = put(me, file.String())
	var u struct{ ID, Picture string }
	if err := json.Unmarshal(w.Body.Bytes(), &u); w.Code != http.StatusOK || err != nil || u.Picture == "" {
		t.Fatalf("uploaded: %d %s", w.Code, w.Body)
	}
	who, err := a.auth.AuthState(t.Context(), me)
	if err != nil || who.User == nil {
		t.Fatalf("%+v, %v", who, err)
	}
	if token := who.User.PictureToken; token == "" || strings.Contains(w.Body.String(), token) {
		t.Errorf("the token %q is missing, or told: %s", token, w.Body)
	}
	mine, public := "/api/me/picture?v="+u.Picture, "/api/pictures/"+who.User.PictureToken
	for _, c := range []struct{ path, cookie, cache string }{
		{mine, me, "private, max-age=31536000, immutable"}, {public, "", "private, max-age=60"},
	} {
		w := do(a, req{method: "GET", path: c.path, cookie: c.cookie})
		if h := w.Header(); w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "\xff\xd8") || h.Get("Content-Type") != "image/jpeg" || h.Get("Cache-Control") != c.cache {
			t.Errorf("%s: %d %v", c.path, w.Code, h)
		}
	}
	want(t, "one's own, signed out", do(a, req{method: "GET", path: mine}), http.StatusUnauthorized, "signed_out")
	want(t, "another version", do(a, req{method: "GET", path: "/api/me/picture?v=x", cookie: me}), http.StatusNotFound, "no_picture")
	want(t, "by its version", do(a, req{method: "GET", path: "/api/pictures/" + u.Picture}), http.StatusNotFound, "no_picture")

	want(t, "removed", do(a, req{method: "DELETE", path: "/api/me/picture", cookie: me}), http.StatusOK, "")
	w = do(a, req{method: "GET", path: public})
	want(t, "gone", w, http.StatusNotFound, "no_picture")
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("its absence is kept: %v", w.Header())
	}

	// An admin sees and removes anyone's; the address an app got goes too, and the person may add another.
	enroll(t, a, me)
	w = do(a, req{method: "POST", path: "/api/admin/invites", body: `{"email":"bo@example.com"}`, cookie: me})
	_, invite, _ := strings.Cut(w.Body.String(), "token=")
	invite, _, _ = strings.Cut(invite, `"`)
	w = do(a, req{method: "POST", path: "/api/invites/accept", body: `{"token":"` + invite + `","name":"Bo","username":"bo.b","password":"` + pw + `"}`})
	bo := sessionOf(t, w).Value
	if who, err = a.auth.AuthState(t.Context(), bo); err != nil || who.User == nil {
		t.Fatalf("%+v, %v", who, err)
	}
	boID := who.User.ID
	of := "/api/admin/users/" + boID + "/picture"
	want(t, "none to remove", do(a, req{method: "DELETE", path: of, cookie: me}), http.StatusNotFound, "no_picture")
	if err := json.Unmarshal(put(bo, file.String()).Body.Bytes(), &u); err != nil || u.ID != boID {
		t.Fatalf("%+v, %v", u, err)
	}
	if who, err = a.auth.AuthState(t.Context(), bo); err != nil {
		t.Fatal(err)
	}
	public = "/api/pictures/" + who.User.PictureToken
	want(t, "an admin sees it", do(a, req{method: "GET", path: of + "?v=" + u.Picture, cookie: me}), http.StatusOK, "")
	want(t, "a member doesn't", do(a, req{method: "GET", path: of + "?v=" + u.Picture, cookie: bo}), http.StatusForbidden, "admin_only")
	want(t, "a member removes none", do(a, req{method: "DELETE", path: of, cookie: bo}), http.StatusForbidden, "admin_only")
	want(t, "its address", do(a, req{method: "GET", path: public}), http.StatusOK, "")
	want(t, "removed by an admin", do(a, req{method: "DELETE", path: of, cookie: me}), http.StatusNoContent, "")
	want(t, "its address, after", do(a, req{method: "GET", path: public}), http.StatusNotFound, "no_picture")
	want(t, "nobody's", do(a, req{method: "DELETE", path: "/api/admin/users/nobody/picture", cookie: me}), http.StatusNotFound, "not_found")
	want(t, "another one", put(bo, file.String()), http.StatusOK, "")
	off := newAPI(t, config.Config{}, nil)
	want(t, "off", do(off, req{method: "PUT", path: "/api/me/picture", body: file.String(), cookie: setUp(t, off)}), http.StatusBadRequest, "pictures_off")
}

// An app asks for a picture with its secret, by the version the sync gave it.
func TestAppsPicture(t *testing.T) {
	h, st := newApps(t)
	ana, bo := newPerson(t, st, "Ana"), newPerson(t, st, "Bo")
	if err := st.SetPicture(t.Context(), ana, "NAME", "TOKEN"); err != nil {
		t.Fatal(err)
	}
	if w := call(h, "GET", "/api/v1/snapshot", ""); !strings.Contains(w.Body.String(), `"picture":"NAME"`) || strings.Contains(w.Body.String(), "TOKEN") {
		t.Errorf("snapshot: %s", w.Body)
	}
	path := "/api/v1/users/" + ana + "/picture/"
	if w := call(h, "GET", path+"NAME", ""); w.Code != http.StatusOK || w.Body.String() != "jpeg" || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Errorf("picture: %d %s", w.Code, w.Body)
	}
	want(t, "another version", call(h, "GET", path+"OLD", ""), http.StatusNotFound, "no_picture")
	want(t, "someone else's", call(h, "GET", "/api/v1/users/"+bo+"/picture/NAME", ""), http.StatusNotFound, "no_picture")
	want(t, "no secret", call(h, "GET", path+"NAME", "", "trek", "wrong"), http.StatusUnauthorized, "invalid_client")
}
