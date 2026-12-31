package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitidy/demo"
)

// The website's demo: this server built for the browser (make demo), its database in the tab's memory. It answers the
// requests web/app/src/demo hands it instead of listening. The page's own address and settings are in the environment.

func init() { serveDemo = runDemo }

func runDemo() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Version = version
	cfg.HashCost = 4 // bcrypt's lowest: the passwords are made up, and a browser is slow at it
	http.DefaultTransport = offline{}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	ctx := context.Background()
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	device := make([]byte, 32)
	_, _ = rand.Read(device)
	handler, _, err := wire(ctx, cfg, st, nil, device, time.Now, log)
	if err != nil {
		return err
	}
	demo.Serve(ctx, handler)
	return nil
}

// demoIssuer is the made-up outside provider (web/app/src/demo/seed.ts).
const demoIssuer = "https://login.example.org"

// offline is the way out of a server in a tab: there is none. It answers for the made-up provider alone, whose
// configuration kipitid reads before adding it.
type offline struct{}

func (offline) RoundTrip(r *http.Request) (*http.Response, error) {
	path, ok := strings.CutPrefix(r.URL.String(), demoIssuer)
	if !ok || path != "/.well-known/openid-configuration" {
		return nil, errors.New("the demo makes no request")
	}
	doc, err := json.Marshal(map[string]string{"issuer": demoIssuer, "authorization_endpoint": demoIssuer + "/authorize",
		"token_endpoint": demoIssuer + "/token", "jwks_uri": demoIssuer + "/keys"})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
		Body: io.NopCloser(bytes.NewReader(doc)), Request: r}, nil
}
