package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	// ErrPicturesOff refuses a picture while kipitid has no bucket for them.
	ErrPicturesOff = domain.Coded(domain.ErrInvalid, "pictures_off", "this kipitid keeps no pictures")
	// ErrInvalidPicture is a file that isn't a PNG or JPEG image.
	ErrInvalidPicture = domain.Coded(domain.ErrInvalid, "invalid_picture", "a picture is a PNG or JPEG image")
	// ErrPictureTooLarge is a picture over MaxPictureBytes, or over 1024 pixels a side.
	ErrPictureTooLarge = domain.Coded(domain.ErrInvalid, "picture_too_large", "a picture is at most 1 MB and 1024×1024")
	// ErrNoPicture is a picture asked for that nobody has, or no longer.
	ErrNoPicture = domain.Coded(domain.ErrNotFound, "no_picture", "no picture here")
)

const (
	// MaxPictureBytes is the largest picture file taken. The account page shrinks the photo before it sends it.
	MaxPictureBytes = 1 << 20
	maxPictureSide  = 1024
	// maxScans is how many passes a progressive JPEG may take, some 10 in a real one: each costs a walk of the whole
	// image, and a file of 1 MB has room for 80,000, a minute of decoding.
	maxScans = 64
	// pictureSide is each side of the picture kept, unless the file's are smaller.
	pictureSide = 256
	// uploadTime is how long an upload has to end up someone's before it is deleted.
	uploadTime = time.Hour
	// SweepEvery is how often SweepPictures runs.
	SweepEvery = time.Minute
)

// decoding lets one picture be decoded at a time, some 15 MB at most: anyone with an account may send one.
var decoding = make(chan struct{}, 1)

// SetPicture replaces me's picture. Only a PNG or JPEG goes in, and never as sent: it is decoded, cut to a square,
// shrunk and encoded again, which drops its metadata (where it was taken) and anything else the file held.
func (s *Service) SetPicture(ctx context.Context, me domain.User, data []byte) (domain.User, error) {
	if s.opts.Pictures == nil {
		return domain.User{}, ErrPicturesOff
	}
	small, err := portrait(ctx, data)
	if err != nil {
		return domain.User{}, err
	}
	name := rand.Text()
	// Written down before it is stored, so that whatever fails next leaves no picture behind.
	if err := s.repos.StalePicture(ctx, name, s.now().Add(uploadTime)); err != nil {
		return domain.User{}, err
	}
	if err := s.opts.Pictures.Put(ctx, name, small); err != nil {
		return domain.User{}, err
	}
	me.Picture, me.PictureToken = name, rand.Text()
	return me, s.repos.SetPicture(ctx, me.ID, me.Picture, me.PictureToken)
}

// RemovePicture leaves me without a picture; it works without a bucket too.
func (s *Service) RemovePicture(ctx context.Context, me domain.User) (domain.User, error) {
	me.Picture, me.PictureToken = "", ""
	return me, s.repos.SetPicture(ctx, me.ID, "", "")
}

// RemovePictureOf has an admin remove user id's picture; ErrNoPicture without one. They may upload another.
func (s *Service) RemovePictureOf(ctx context.Context, me domain.User, id string) error {
	if !me.IsAdmin() {
		return ErrNotAdmin
	}
	u, err := s.repos.GetUser(ctx, id)
	if err != nil {
		return err
	}
	if u.Picture == "" {
		return ErrNoPicture
	}
	if _, err := s.RemovePicture(ctx, u); err != nil {
		return err
	}
	s.Record(ctx, domain.AuditEvent{Kind: domain.AuditPictureRemoved, Email: u.Email, Actor: me.Email})
	return nil
}

// Picture is user id's picture of that version (User.Picture), a JPEG; ErrNoPicture once it isn't theirs.
func (s *Service) Picture(ctx context.Context, id, version string) ([]byte, error) {
	u, err := s.repos.GetUser(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) || err == nil && u.Picture != version {
		return nil, ErrNoPicture
	}
	if err != nil {
		return nil, err
	}
	return s.stored(ctx, u.Picture)
}

// PublicPicture is the picture whose address has token (User.PictureToken), for whoever has it.
func (s *Service) PublicPicture(ctx context.Context, token string) ([]byte, error) {
	name, err := s.repos.PictureByToken(ctx, token)
	if domain.IsKind(err, domain.ErrNotFound) {
		return nil, ErrNoPicture
	}
	if err != nil {
		return nil, err
	}
	return s.stored(ctx, name)
}

func (s *Service) stored(ctx context.Context, name string) ([]byte, error) {
	if s.opts.Pictures == nil || name == "" {
		return nil, ErrNoPicture
	}
	data, err := s.opts.Pictures.Get(ctx, name)
	if domain.IsKind(err, domain.ErrNotFound) {
		return nil, ErrNoPicture
	}
	return data, err
}

// SweepPictures deletes the pictures that are nobody's any more from the bucket, at once and every SweepEvery, until
// ctx ends. One it can't delete is tried again.
func (s *Service) SweepPictures(ctx context.Context) {
	if s.opts.Pictures == nil {
		return
	}
	t := time.NewTicker(SweepEvery)
	defer t.Stop()
	for {
		if err := s.sweepPictures(ctx); err != nil && ctx.Err() == nil {
			s.log.Error("pictures: delete the stale ones, tried again in a minute", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) sweepPictures(ctx context.Context) error {
	for {
		names, err := s.repos.DuePictures(ctx, s.now())
		if err != nil || len(names) == 0 {
			return err
		}
		for _, name := range names {
			if err := s.opts.Pictures.Delete(ctx, name); err != nil {
				return err
			}
			if err := s.repos.ForgetPicture(ctx, name); err != nil {
				return err
			}
		}
	}
}

// portrait is the middle square of the image in data, small, as a JPEG on white.
func portrait(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) > MaxPictureBytes {
		return nil, ErrPictureTooLarge
	}
	// The size first, from the header: a small file can claim a huge image.
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg") {
		return nil, ErrInvalidPicture
	}
	if cfg.Width > maxPictureSide || cfg.Height > maxPictureSide {
		return nil, ErrPictureTooLarge
	}
	if format == "jpeg" && bytes.Count(data, []byte{0xff, 0xda}) > maxScans {
		return nil, ErrInvalidPicture
	}
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidPicture
	}
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	square := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(square, square.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(square, square.Bounds(), img, b.Min.Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2)), draw.Over)
	var out bytes.Buffer
	err = jpeg.Encode(&out, shrink(square, pictureSide), &jpeg.Options{Quality: 85})
	return out.Bytes(), err
}
