package poke

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A poke is an empty POST; an app answering anything but 2xx, redirecting, or too slow is a failed poke.
func TestPoke(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body)+" "+r.Header.Get("Content-Length"))
		switch r.URL.Path {
		case "/poke":
			w.WriteHeader(http.StatusAccepted)
		case "/moved":
			http.Redirect(w, r, "/poke", http.StatusFound)
		case "/slow":
			<-r.Context().Done()
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	p := New()
	ctx := context.Background()
	if err := p.Poke(ctx, srv.URL+"/poke"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "POST /poke  0" {
		t.Errorf("requests = %q", got)
	}
	for _, path := range []string{"/broken", "/moved"} {
		if err := p.Poke(ctx, srv.URL+path); err == nil {
			t.Errorf("%s: no error", path)
		}
	}
	if len(got) != 3 {
		t.Errorf("a redirect was followed: %q", got)
	}
	short, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if err := p.Poke(short, srv.URL+"/slow"); err == nil {
		t.Error("slow: no error")
	}
	if err := p.Poke(ctx, "ftp://"+srv.Listener.Addr().String()); err == nil {
		t.Error("ftp: no error")
	}
}
