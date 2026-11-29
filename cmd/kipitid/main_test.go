package main

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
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

// The device key outlives a restart, readable by kipitid alone: a new key would forget every known device.
func TestDeviceKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "device.key")
	first, err := deviceKey(path)
	if err != nil || len(first) != 32 {
		t.Fatalf("first = %d bytes, %v", len(first), err)
	}
	again, err := deviceKey(path)
	if err != nil || !bytes.Equal(first, again) {
		t.Errorf("after restart: same = %v, %v", bytes.Equal(first, again), err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, %v", fi.Mode().Perm(), err)
	}
	if _, err := deviceKey(filepath.Join(t.TempDir(), "missing", "device.key")); err == nil {
		t.Error("unwritable dir: no error")
	}
	// A truncated or hand-written key would sign device cookies weakly: refuse to start.
	short := filepath.Join(t.TempDir(), "device.key")
	if err := os.WriteFile(short, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := deviceKey(short); err == nil {
		t.Error("short key: no error")
	}
}
