package auth

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"image"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

func (f *fakeRepos) StalePicture(_ context.Context, name string, due time.Time) error {
	f.staleMu.Lock()
	defer f.staleMu.Unlock()
	f.stale[name] = due
	return f.err("StalePicture")
}

func (f *fakeRepos) SetPicture(ctx context.Context, id, name, token string) error {
	if err := f.err("SetPicture"); err != nil {
		return err
	}
	u, err := f.GetUser(ctx, id)
	if err != nil {
		return err
	}
	f.staleMu.Lock()
	defer f.staleMu.Unlock()
	delete(f.stale, name)
	if u.Picture != "" {
		f.stale[u.Picture] = f.now()
	}
	u.Picture, u.PictureToken = name, token
	f.Put(u)
	return nil
}

func (f *fakeRepos) PictureByToken(ctx context.Context, token string) (string, error) {
	if err := f.err("PictureByToken"); err != nil {
		return "", err
	}
	us, err := f.ListUsers(ctx)
	i := slices.IndexFunc(us, func(u domain.User) bool { return u.PictureToken == token })
	if i < 0 {
		return "", cmp.Or(err, domain.ErrNotFound)
	}
	return us[i].Picture, nil
}

func (f *fakeRepos) DuePictures(_ context.Context, now time.Time) ([]string, error) {
	f.staleMu.Lock()
	defer f.staleMu.Unlock()
	var out []string
	for name, due := range f.stale {
		if !due.After(now) {
			out = append(out, name)
		}
	}
	return out, f.err("DuePictures")
}

func (f *fakeRepos) ForgetPicture(_ context.Context, name string) error {
	f.staleMu.Lock()
	defer f.staleMu.Unlock()
	delete(f.stale, name)
	return f.err("ForgetPicture")
}

// bucket is a domain.PictureStore in memory, failing with fail.
type bucket struct {
	mu   sync.Mutex
	objs map[string][]byte
	fail error
}

func (b *bucket) Put(_ context.Context, name string, jpeg []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail == nil {
		b.objs[name] = jpeg
	}
	return b.fail
}

func (b *bucket) Get(_ context.Context, name string) ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.objs[name]
	if !ok {
		return nil, cmp.Or(b.fail, domain.ErrNotFound)
	}
	return data, b.fail
}

func (b *bucket) Delete(_ context.Context, name string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail == nil {
		delete(b.objs, name)
	}
	return b.fail
}

// withPictures is newEnv with a bucket, and someone signed up.
func withPictures(t *testing.T) (*env, *bucket, domain.User) {
	t.Helper()
	b := &bucket{objs: map[string][]byte{}}
	e := newEnv(t, false, Options{Pictures: b})
	return e, b, e.admin(t)
}

func TestSetPicture(t *testing.T) {
	e, b, me := withPictures(t)
	if st, _ := e.svc.AuthState(ctx, ""); !st.Pictures {
		t.Error("the page doesn't know pictures are on")
	}
	seen := map[string]bool{"": true}
	for _, c := range []struct {
		format     string
		w, h, side int
	}{{"png", 1024, 512, 256}, {"jpeg", 300, 1000, 256}, {"png", 64, 100, 64}} {
		var err error
		if me, err = e.svc.SetPicture(ctx, me, encoded(t, c.format, c.w, c.h)); err != nil {
			t.Fatalf("%s %dx%d: %v", c.format, c.w, c.h, err)
		}
		if seen[me.Picture] || seen[me.PictureToken] {
			t.Errorf("reused %q or %q", me.Picture, me.PictureToken)
		}
		seen[me.Picture], seen[me.PictureToken] = true, true
		data, err := e.svc.Picture(ctx, me.ID, me.Picture)
		if err != nil {
			t.Fatal(err)
		}
		if public, err := e.svc.PublicPicture(ctx, me.PictureToken); err != nil || !bytes.Equal(public, data) {
			t.Errorf("by its token: %d bytes, %v", len(public), err)
		}
		img, format, err := image.Decode(bytes.NewReader(data))
		if err != nil || format != "jpeg" || img.Bounds().Size() != image.Pt(c.side, c.side) {
			t.Fatalf("%s %dx%d kept as %s %v, %v", c.format, c.w, c.h, format, img.Bounds(), err)
		}
		// The middle square: still red on its left; what was clear in the PNG is white, not black.
		if r, g, _, _ := img.At(2, 2).RGBA(); r>>8 < 200 || g>>8 > 60 {
			t.Errorf("%s left %v", c.format, img.At(2, 2))
		}
		if r, g, _, _ := img.At(c.side-3, 2).RGBA(); c.format == "png" && (r>>8 < 240 || g>>8 < 240) {
			t.Errorf("right %v", img.At(c.side-3, 2))
		}
	}
	// The ones replaced go at the next sweep; the last stays until it is removed.
	if err := e.svc.sweepPictures(ctx); err != nil || len(b.objs) != 1 || b.objs[me.Picture] == nil {
		t.Errorf("%d pictures left, %v", len(b.objs), err)
	}
	old := me
	me, err := e.svc.RemovePicture(ctx, me)
	if err != nil || me.Picture != "" {
		t.Fatal(me.Picture, err)
	}
	_, err = e.svc.Picture(ctx, me.ID, old.Picture)
	is(t, "removed", err, ErrNoPicture)
	_, err = e.svc.Picture(ctx, me.ID, "")
	is(t, "no version", err, ErrNoPicture)
	_, err = e.svc.Picture(ctx, "nobody", old.Picture)
	is(t, "nobody", err, ErrNoPicture)
	for _, token := range []string{old.PictureToken, old.Picture, "", me.ID} {
		_, err = e.svc.PublicPicture(ctx, token)
		is(t, "token "+token, err, ErrNoPicture)
	}
	if err := e.svc.sweepPictures(ctx); err != nil || len(b.objs) != 0 || len(e.repos.stale) != 0 {
		t.Errorf("%d pictures left, %d to delete, %v", len(b.objs), len(e.repos.stale), err)
	}
}

// An admin removes someone's picture, which the log keeps; its address stops, and they may add another.
func TestRemovePictureOf(t *testing.T) {
	e, _, admin := withPictures(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "a member", e.svc.RemovePictureOf(ctx, bo, admin.ID), ErrNotAdmin)
	is(t, "nobody", e.svc.RemovePictureOf(ctx, admin, "nobody"), accounts.ErrNotFound)
	is(t, "none", e.svc.RemovePictureOf(ctx, admin, bo.ID), ErrNoPicture)
	bo, err := e.svc.SetPicture(ctx, bo, encoded(t, "png", 8, 8))
	if err != nil {
		t.Fatal(err)
	}
	e.repos.Fail["SetPicture"] = true
	is(t, "database down", e.svc.RemovePictureOf(ctx, admin, bo.ID), errStorage)
	e.repos.Fail["SetPicture"] = false
	is(t, "removed", e.svc.RemovePictureOf(ctx, admin, bo.ID), nil)
	if ev := e.lastEvent(); ev.Kind != domain.AuditPictureRemoved || ev.Email != bo.Email || ev.Actor != admin.Email {
		t.Errorf("audit %+v", ev)
	}
	_, err = e.svc.PublicPicture(ctx, bo.PictureToken)
	is(t, "its address", err, ErrNoPicture)
	if again, err := e.svc.SetPicture(ctx, e.get(t, bo.ID), encoded(t, "png", 8, 8)); err != nil || again.Picture == "" {
		t.Errorf("another: %q, %v", again.Picture, err)
	}
}

// What the file says besides its pixels isn't kept: a phone writes where the photo was taken.
func TestPictureKeepsNoMetadata(t *testing.T) {
	e, _, me := withPictures(t)
	photo := encoded(t, "jpeg", 40, 40)
	exif := append([]byte("\xff\xe1\x00\x1cExif\x00\x00"), "GPS 48.85837 2.29448"...)
	photo = slices.Concat(photo[:2], exif, photo[2:], []byte("<script>alert(1)</script>"))
	me, err := e.svc.SetPicture(ctx, me, photo)
	if err != nil {
		t.Fatal(err)
	}
	data, err := e.svc.Picture(ctx, me.ID, me.Picture)
	if err != nil || bytes.Contains(data, []byte("GPS")) || bytes.Contains(data, []byte("Exif")) || bytes.Contains(data, []byte("script")) {
		t.Errorf("kept %q, %v", data, err)
	}
}

func TestSetPictureRefused(t *testing.T) {
	e, b, me := withPictures(t)
	truncated := encoded(t, "png", 64, 64)
	photo := encoded(t, "jpeg", 8, 8)
	for name, c := range map[string]struct {
		data []byte
		want error
	}{
		"a scan bomb":     {slices.Concat(photo[:len(photo)-2], bytes.Repeat([]byte{0xff, 0xda}, maxScans)), ErrInvalidPicture},
		"an SVG":          {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), ErrInvalidPicture},
		"a GIF":           {encoded(t, "gif", 8, 8), ErrInvalidPicture},
		"nothing":         {nil, ErrInvalidPicture},
		"a truncated PNG": {truncated[:len(truncated)-20], ErrInvalidPicture},
		"too many bytes":  {make([]byte, MaxPictureBytes+1), ErrPictureTooLarge},
		"too wide":        {encoded(t, "png", maxPictureSide+1, 1), ErrPictureTooLarge},
		"too tall":        {encoded(t, "jpeg", 8, maxPictureSide+1), ErrPictureTooLarge},
	} {
		_, err := e.svc.SetPicture(ctx, me, c.data)
		is(t, name, err, c.want)
	}
	if len(b.objs) != 0 || len(e.repos.stale) != 0 {
		t.Errorf("kept %d, %d to delete", len(b.objs), len(e.repos.stale))
	}
	// Someone who goes away while others' pictures are decoded.
	decoding <- struct{}{}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	_, err := e.svc.SetPicture(gone, me, encoded(t, "png", 8, 8))
	<-decoding
	is(t, "gone", err, context.Canceled)
}

// Whatever fails, no picture is left in the bucket that nobody has.
func TestPictureFailures(t *testing.T) {
	e, b, me := withPictures(t)
	file := encoded(t, "png", 8, 8)
	for _, call := range []string{"StalePicture", "SetPicture"} {
		e.repos.Fail[call] = true
		_, err := e.svc.SetPicture(ctx, me, file)
		is(t, call, err, errStorage)
		e.repos.Fail[call] = false
	}
	down := errors.New("bucket down")
	b.fail = down
	_, err := e.svc.SetPicture(ctx, me, file)
	is(t, "bucket down", err, down)
	b.fail = nil
	e.clock.Advance(uploadTime)
	if err := e.svc.sweepPictures(ctx); err != nil || len(b.objs) != 0 {
		t.Errorf("%d pictures left, %v", len(b.objs), err)
	}

	if me, err = e.svc.SetPicture(ctx, me, file); err != nil {
		t.Fatal(err)
	}
	b.fail = down
	_, err = e.svc.Picture(ctx, me.ID, me.Picture)
	is(t, "read", err, down)
	b.fail = nil
	for _, call := range []string{"GetUser", "PictureByToken"} {
		e.repos.Fail[call] = true
	}
	_, err = e.svc.Picture(ctx, me.ID, me.Picture)
	is(t, "GetUser", err, errStorage)
	_, err = e.svc.PublicPicture(ctx, me.PictureToken)
	is(t, "PictureByToken", err, errStorage)
	clear(e.repos.Fail)

	if _, err = e.svc.RemovePicture(ctx, me); err != nil {
		t.Fatal(err)
	}
	b.fail = down
	is(t, "sweep", e.svc.sweepPictures(ctx), down)
	b.fail = nil
	for _, call := range []string{"DuePictures", "ForgetPicture"} {
		e.repos.Fail[call] = true
		is(t, call, e.svc.sweepPictures(ctx), errStorage)
		e.repos.Fail[call] = false
	}
}

// Turning the bucket off later: nobody has a picture any more, and one can still be removed.
func TestPicturesOff(t *testing.T) {
	e, _, me := withPictures(t)
	me, err := e.svc.SetPicture(ctx, me, encoded(t, "png", 8, 8))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.opts.Pictures = nil
	if st, _ := e.svc.AuthState(ctx, ""); st.Pictures {
		t.Error("the page offers pictures")
	}
	_, err = e.svc.Picture(ctx, me.ID, me.Picture)
	is(t, "read", err, ErrNoPicture)
	_, err = e.svc.PublicPicture(ctx, me.PictureToken)
	is(t, "by its token", err, ErrNoPicture)
	_, err = e.svc.SetPicture(ctx, me, encoded(t, "png", 8, 8))
	is(t, "set", err, ErrPicturesOff)
	if me, err = e.svc.RemovePicture(ctx, me); err != nil || me.Picture != "" {
		t.Error(me.Picture, err)
	}
	e.svc.SweepPictures(ctx) // returns
}

func TestSweepPictures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e, b, me := withPictures(t)
		me, err := e.svc.SetPicture(ctx, me, encoded(t, "png", 8, 8))
		if err != nil {
			t.Fatal(err)
		}
		running, stop := context.WithCancel(ctx)
		go e.svc.SweepPictures(running)
		synctest.Wait()
		if _, err := e.svc.RemovePicture(ctx, me); err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		b.fail = errors.New("bucket down")
		b.mu.Unlock()
		time.Sleep(SweepEvery + time.Second)
		b.mu.Lock()
		if len(b.objs) != 1 {
			t.Error("deleted from a bucket that is down")
		}
		b.fail = nil
		b.mu.Unlock()
		time.Sleep(SweepEvery)
		b.mu.Lock()
		if len(b.objs) != 0 {
			t.Error("not tried again")
		}
		b.mu.Unlock()
		stop()
		synctest.Wait()
	})
}
