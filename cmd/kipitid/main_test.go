package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// Every phase of a request has a deadline: a client sending slowly (slowloris) can't hold a connection, or a
// limiter's slot, for long.
func TestServerTimeouts(t *testing.T) {
	srv := newServer(context.Background(), config.Config{Addr: ":0"}, http.NotFoundHandler())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Errorf("timeouts = %v, %v, %v, %v", srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout)
	}
}
