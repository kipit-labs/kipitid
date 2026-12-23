package pictures

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// fakeS3 is a bucket "pics" for the key "id": PUT, GET and DELETE of an object, signed requests only.
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string]string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=id/") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	data, ok := f.objs[r.URL.Path]
	switch {
	case !strings.HasPrefix(r.URL.Path, "/pics/"):
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<Error><Code>NoSuchBucket</Code></Error>")
	case r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		if strings.HasPrefix(r.Header.Get("X-Amz-Content-Sha256"), "STREAMING") { // size;chunk-signature=…\r\n<size bytes>
			in := bufio.NewReader(strings.NewReader(string(body)))
			line, _ := in.ReadString('\n')
			size, _ := strconv.ParseInt(strings.SplitN(line, ";", 2)[0], 16, 64)
			body, _ = io.ReadAll(io.LimitReader(in, size))
		}
		f.objs[r.URL.Path] = string(body)
		w.Header().Set("ETag", `"x"`)
	case r.Method == http.MethodDelete:
		delete(f.objs, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	case !ok:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
	default:
		w.Header().Set("ETag", `"x"`)
		w.Header().Set("Last-Modified", "Wed, 23 Dec 2026 10:00:00 GMT")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = io.WriteString(w, data)
	}
}

func TestS3(t *testing.T) {
	f := &fakeS3{objs: map[string]string{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	ctx := context.Background()
	store, err := NewS3(Config{Endpoint: srv.URL, Bucket: "pics", AccessKey: "id", SecretKey: "secret", Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "A", []byte("jpeg")); err != nil || f.objs["/pics/pictures/A.jpg"] != "jpeg" {
		t.Fatalf("put: %v, %q", err, f.objs)
	}
	if got, err := store.Get(ctx, "A"); err != nil || string(got) != "jpeg" {
		t.Errorf("get: %q, %v", got, err)
	}
	for range 2 { // again is a no-op
		if err := store.Delete(ctx, "A"); err != nil || len(f.objs) != 0 {
			t.Errorf("delete: %v, %v", err, f.objs)
		}
	}
	if _, err := store.Get(ctx, "A"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("get what is gone: %v", err)
	}
	// A missing bucket is the operator's to see, not a picture nobody has.
	other, err := NewS3(Config{Endpoint: srv.URL, Bucket: "nope", AccessKey: "id", SecretKey: "secret", Region: "us-east-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Get(ctx, "A"); err == nil || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("no bucket: %v", err)
	}
}

func TestNewS3Refused(t *testing.T) {
	for _, endpoint := range []string{"", "rustfs:9000", "ftp://rustfs", "http://user:pw@rustfs", "http://rustfs/path", "://"} {
		if _, err := NewS3(Config{Endpoint: endpoint, Bucket: "pics", AccessKey: "id", SecretKey: "s"}); err == nil {
			t.Errorf("%q accepted", endpoint)
		}
	}
}
