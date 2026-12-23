// Package pictures keeps the people's pictures in an S3-compatible bucket (RustFS, MinIO, R2, AWS…). The bucket stays
// private: kipitid reads it with its own credentials, and nobody gets an address in it.
package pictures

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Config is where the bucket is.
type Config struct {
	// Endpoint is the S3 URL, e.g. http://rustfs:9000 or https://s3.example.com.
	Endpoint, Bucket, AccessKey, SecretKey, Region string
}

const (
	// timeout bounds one call: a bucket that hangs fails the request, not the page.
	timeout = 15 * time.Second
	// maxBytes is how much of an object is read: what kipitid stores is far smaller.
	maxBytes = 1 << 20
)

type s3 struct {
	cl     *minio.Client
	bucket string
}

// NewS3 is the store in c's bucket, with path-style URLs so RustFS and MinIO work without wildcard DNS. It doesn't
// connect: kipitid starts without its bucket.
func NewS3(c Config) (domain.PictureStore, error) {
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("KIPITID_S3_ENDPOINT must be an http(s) URL without a path")
	}
	cl, err := minio.New(u.Host, &minio.Options{Creds: credentials.NewStaticV4(c.AccessKey, c.SecretKey, ""),
		Secure: u.Scheme == "https", Region: c.Region, BucketLookup: minio.BucketLookupPath, MaxRetries: 3})
	if err != nil {
		return nil, err
	}
	return &s3{cl: cl, bucket: c.Bucket}, nil
}

func key(name string) string { return "pictures/" + name + ".jpg" }

func (s *s3) Put(ctx context.Context, name string, jpeg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := s.cl.PutObject(ctx, s.bucket, key(name), bytes.NewReader(jpeg), int64(len(jpeg)), minio.PutObjectOptions{ContentType: "image/jpeg"})
	return err
}

func (s *s3) Get(ctx context.Context, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	obj, err := s.cl.GetObject(ctx, s.bucket, key(name), minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = obj.Close() }()
	data, err := io.ReadAll(io.LimitReader(obj, maxBytes))
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return nil, domain.ErrNotFound
	}
	return data, err
}

func (s *s3) Delete(ctx context.Context, name string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return s.cl.RemoveObject(ctx, s.bucket, key(name), minio.RemoveObjectOptions{})
}
