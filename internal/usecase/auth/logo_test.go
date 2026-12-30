package auth

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func (f *fakeRepos) SetLogo(_ context.Context, logo []byte, hash string) error {
	if err := f.err("SetLogo"); err != nil {
		return err
	}
	f.logo, f.brand.Logo = logo, hash
	return nil
}

func (f *fakeRepos) GetLogo(context.Context) ([]byte, error) {
	if f.brand.Logo == "" {
		return nil, domain.ErrNotFound
	}
	return f.logo, f.err("GetLogo")
}

// encoded is a w×h image, half red and half transparent, in format.
func encoded(t *testing.T, format string, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w / 2 {
			img.Set(x, y, color.NRGBA{R: 255, A: 255})
		}
	}
	var b bytes.Buffer
	var err error
	switch format {
	case "png":
		err = png.Encode(&b, img)
	case "jpeg":
		err = jpeg.Encode(&b, img, nil)
	case "gif":
		err = gif.Encode(&b, img, nil)
	}
	if err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A PNG or JPEG logo is kept as a PNG of at most 512 pixels a side, its proportions kept; the state gives its hash.
func TestSetLogo(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	for _, c := range []struct {
		format string
		w, h   int
		want   image.Point
	}{{"png", 1024, 512, image.Pt(512, 256)}, {"jpeg", 300, 1000, image.Pt(153, 512)}, {"png", 64, 64, image.Pt(64, 64)}} {
		b, err := e.svc.SetLogo(ctx, admin, encoded(t, c.format, c.w, c.h))
		if err != nil || b.Logo == "" {
			t.Fatalf("%s %dx%d: %+v, %v", c.format, c.w, c.h, b, err)
		}
		if st, _ := e.svc.AuthState(ctx, ""); st.Branding.Logo != b.Logo {
			t.Errorf("state %+v", st.Branding)
		}
		logo, hash, err := e.svc.Logo(ctx)
		if err != nil || hash != b.Logo {
			t.Fatal(hash, err)
		}
		img, format, err := image.Decode(bytes.NewReader(logo))
		if err != nil || format != "png" || img.Bounds().Size() != c.want {
			t.Errorf("%s %dx%d kept as %s %v, %v", c.format, c.w, c.h, format, img.Bounds(), err)
			continue
		}
		// Shrunk, the red half stays red and the other half isn't (clear in a PNG, black in a JPEG, which has no alpha).
		if r, _, _, a := img.At(0, 0).RGBA(); r>>8 < 250 || a>>8 < 250 {
			t.Errorf("left %v", img.At(0, 0))
		}
		if r, _, _, _ := img.At(c.want.X-1, 0).RGBA(); r>>8 > 5 {
			t.Errorf("right %v", img.At(c.want.X-1, 0))
		}
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditBrandingChanged || ev.Detail != "logo" || ev.Actor != admin.Email {
		t.Errorf("audit %+v", ev)
	}
	// The page shows what a save answers, the logo too.
	if b, err := e.svc.SetBranding(ctx, admin, domain.Branding{Name: "Acme", Logo: "not mine to set"}); err != nil || b.Name != "Acme" || b.Logo != e.svc.Branding(ctx).Logo || b.Logo == "not mine to set" {
		t.Errorf("theme saved: %+v, %v", b, err)
	}
	if b, err := e.svc.RemoveLogo(ctx, admin); err != nil || b.Logo != "" {
		t.Errorf("removed: %+v, %v", b, err)
	}
	_, _, err := e.svc.Logo(ctx)
	is(t, "no logo", err, ErrNoLogo)
}

func TestSetLogoRefused(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	member, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.SetLogo(ctx, member, encoded(t, "png", 8, 8))
	is(t, "a member", err, ErrNotAdmin)
	_, err = e.svc.RemoveLogo(ctx, member)
	is(t, "a member removes", err, ErrNotAdmin)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	truncated := encoded(t, "png", 64, 64)
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"an SVG":            {svg, ErrInvalidLogo},
		"a GIF":             {encoded(t, "gif", 8, 8), ErrInvalidLogo},
		"a truncated PNG":   {truncated[:len(truncated)-20], ErrInvalidLogo},
		"too many bytes":    {make([]byte, MaxLogoBytes+1), ErrLogoTooLarge},
		"too wide":          {encoded(t, "png", maxLogoSide+1, 1), ErrLogoTooLarge},
		"too tall":          {encoded(t, "jpeg", 8, maxLogoSide+1), ErrLogoTooLarge},
		"a storage failure": {encoded(t, "png", 8, 8), errStorage},
	} {
		e.repos.Fail["SetLogo"] = name == "a storage failure"
		_, err := e.svc.SetLogo(ctx, admin, c.data)
		is(t, name, err, c.want)
	}
	if e.repos.brand.Logo != "" {
		t.Errorf("kept %+v", e.repos.brand)
	}
	e.repos.Fail["SetLogo"] = true
	_, err = e.svc.RemoveLogo(ctx, admin)
	is(t, "remove, storage down", err, errStorage)
	e.repos.Fail["SetLogo"] = false
	_, _ = e.svc.SetLogo(ctx, admin, encoded(t, "png", 8, 8))
	e.repos.Fail["GetLogo"] = true
	_, _, err = e.svc.Logo(ctx)
	is(t, "read, storage down", err, errStorage)
}
