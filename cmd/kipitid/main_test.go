package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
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

func TestCommands(t *testing.T) {
	if err := run([]string{"keys", "drop"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("unknown command: %v", err)
	}
	for _, cmd := range [][]string{{"secret-key"}, {"secret-key", "--hex"}} {
		if err := run(cmd); err != nil {
			t.Errorf("%v: %v", cmd, err)
		}
	}
	// keys rotate reads the configuration: a broken one stops it.
	t.Setenv("KIPITID_CLIENTS", "[")
	if err := run([]string{"keys", "rotate"}); err == nil {
		t.Error("keys rotate with a broken configuration")
	}
	cfg := config.Config{DataDir: t.TempDir(), SecretKey: "not a key"}
	if err := rotateKey(context.Background(), cfg, io.Discard); err == nil || !strings.Contains(err.Error(), "KIPITID_SECRET_KEY") {
		t.Errorf("rotate with a bad secret key: %v", err)
	}
	cfg.DataDir = filepath.Join(cfg.DataDir, "missing")
	if err := rotateKey(context.Background(), cfg, io.Discard); err == nil {
		t.Error("rotate without a database")
	}
	var out strings.Builder
	cfg = config.Config{DataDir: t.TempDir(), SecretKey: secretKey}
	if err := rotateKey(context.Background(), cfg, &out); err != nil || !strings.Contains(out.String(), "signs from now on") {
		t.Errorf("rotate: %q, %v", out.String(), err)
	}
}

// OpenID Connect doesn't start on a KIPITID_SECRET_KEY that doesn't open its signing key.
func TestWireRefusesAnotherSecretKey(t *testing.T) {
	app := newTestApp(t, withClients)
	cfg := app.cfg
	withClients(&cfg)
	cfg.SecretKey = age.NewIdentity()
	st, err := sqlite.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, _, err := wire(context.Background(), cfg, st, nil, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Error("started with another secret key")
	}
	cfg.SecretKey = "junk"
	if _, _, err := wire(context.Background(), cfg, st, nil, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil))); err == nil {
		t.Error("started with a broken secret key")
	}
}

// A client without a profile is kipit, as every client was before profiles, and kipitid says so at start.
func TestWireWarnsOfClientsWithoutProfile(t *testing.T) {
	app := newTestApp(t, func(c *config.Config) { withClients(c); withGrafana(c) })
	st, err := sqlite.Open(context.Background(), app.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var logs strings.Builder
	if _, _, err := wire(context.Background(), app.cfg, st, nil, nil, time.Now, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logs.String(), `level=WARN msg="client \"trek\" has no profile: treated as kipit; set \"profile\": \"kipit\""`) ||
		strings.Contains(logs.String(), `\"grafana\" has no profile`) {
		t.Errorf("logs = %s", logs.String())
	}
}

// kipitid starts on a hex KIPITID_SECRET_KEY, and its age form opens what that sealed: either can replace the other.
func TestWireWithHexSecretKey(t *testing.T) {
	const hexKey = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"
	const ageKey = "AGE-SECRET-KEY-1QYPQXPQ9QCRSSZG2PVXQ6RS0ZQG3YYC5Z5TPWXQERGD3C8G7RUSQGPQYEE"
	app := newTestApp(t, func(c *config.Config) { withClients(c); c.SecretKey = hexKey })
	var jwks struct{ Keys []any }
	if want(t, "keys", app.browser(t).do("GET", "/oidc/keys", nil, &jwks), http.StatusOK); len(jwks.Keys) != 1 {
		t.Fatalf("jwks = %+v", jwks)
	}
	st, err := sqlite.Open(context.Background(), app.cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := app.cfg
	cfg.SecretKey = ageKey
	if _, _, err := wire(context.Background(), cfg, st, nil, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Errorf("the age form of the key didn't open what the hex form sealed: %v", err)
	}
}

// kipitid epoch new starts a new epoch of the event log, after the operator restored a backup: every app takes a
// snapshot on its next pull.
func TestEpochNew(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.Snapshot(ctx)
	_ = st.Close()
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := newEpoch(ctx, cfg, &out); err != nil || !strings.Contains(out.String(), "new epoch") {
		t.Fatalf("epoch new: %q, %v", out.String(), err)
	}
	st, err = sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if after, err := st.Snapshot(ctx); err != nil || after.Epoch == before.Epoch {
		t.Errorf("epoch %q, was %q, %v", after.Epoch, before.Epoch, err)
	}
	if err := newEpoch(ctx, config.Config{DataDir: filepath.Join(t.TempDir(), "missing")}, io.Discard); err == nil {
		t.Error("epoch new without a database")
	}
	t.Setenv("KIPITID_CLIENTS", "[")
	if err := run([]string{"epoch", "new"}); err == nil || strings.Contains(err.Error(), "usage") {
		t.Errorf("epoch new with a broken configuration: %v", err)
	}
}
