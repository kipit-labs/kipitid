package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"testing"
)

// The admin uploads a logo: kept as a PNG of at most 512 pixels a side, anyone gets it (the sign-in pages show it),
// for good at its hashed URL. An SVG never goes in, members can't touch it, and removed it is gone.
func TestJourneyLogo(t *testing.T) {
	app := newTestApp(t, nil)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 800, 400))); err != nil {
		t.Fatal(err)
	}
	want(t, "a member", bo.do("PUT", "/api/admin/branding/logo", b.String(), nil), http.StatusForbidden, "admin_only")
	want(t, "an SVG", admin.do("PUT", "/api/admin/branding/logo", `<svg xmlns="http://www.w3.org/2000/svg"/>`, nil), http.StatusBadRequest, "invalid_logo")
	want(t, "upload", admin.do("PUT", "/api/admin/branding/logo", b.String(), nil), http.StatusOK)
	var st struct{ Branding struct{ Logo string } }
	anyone := app.client(t)
	anyone.do("GET", "/api/auth/state", nil, &st)
	if st.Branding.Logo == "" {
		t.Fatal("no logo in the state")
	}
	res := anyone.do("GET", "/api/branding/logo?v="+st.Branding.Logo, nil, nil)
	img, format, err := image.Decode(bytes.NewReader(res.body))
	if res.status != http.StatusOK || err != nil || format != "png" || img.Bounds().Dx() != 512 || img.Bounds().Dy() != 256 ||
		res.header.Get("Content-Type") != "image/png" || res.header.Get("X-Content-Type-Options") != "nosniff" ||
		res.header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("logo: %d %s, %v, %v", res.status, format, res.header, err)
	}
	if res := anyone.do("GET", "/api/branding/logo", nil, nil); res.header.Get("Cache-Control") != "no-cache" {
		t.Errorf("unversioned: %v", res.header)
	}
	want(t, "remove", admin.do("DELETE", "/api/admin/branding/logo", nil, nil), http.StatusOK)
	want(t, "gone", anyone.do("GET", "/api/branding/logo", nil, nil), http.StatusNotFound, "no_logo")
	if !has(audit(t, admin), "branding_changed", "") {
		t.Error("no branding_changed event")
	}
}
