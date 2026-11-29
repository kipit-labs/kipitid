package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/kipit-labs/kipitid/internal/config"
	httpdelivery "github.com/kipit-labs/kipitid/internal/delivery/http"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/security"
	"github.com/kipit-labs/kipitid/internal/infrastructure/smtp"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/web/app"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

func main() {
	if err := serve(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// openMailer connects to the mail server, or returns nil when none is set.
func openMailer(cfg config.Config) (domain.Mailer, error) {
	if cfg.SMTP == nil {
		return nil, nil
	}
	return smtp.NewMailer(smtp.Config{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username,
		Password: cfg.SMTP.Password, From: cfg.SMTP.From, Insecure: cfg.SMTP.Insecure})
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Version = version

	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		level = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()

	mailer, err := openMailer(cfg)
	if err != nil {
		return err
	}
	if mailer == nil {
		log.Info("email off: no KIPITID_SMTP_HOST, admins copy reset and invite links by hand")
	}
	key, err := deviceKey(filepath.Join(cfg.DataDir, "device.key"))
	if err != nil {
		return err
	}
	handler, authSvc, err := wire(ctx, cfg, st, mailer, key, log)
	if err != nil {
		return err
	}
	srv := newServer(ctx, cfg, handler)

	errc := make(chan error, 1)
	go func() {
		log.Info("kipitid listening", "addr", cfg.Addr, "version", version)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	err = srv.Shutdown(shutdown)
	authSvc.Wait() // the emails still being sent
	return err
}

// newServer serves handler with a deadline on every phase of a request, so slow clients can't hold connections.
func newServer(ctx context.Context, cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      time.Minute,
		IdleTimeout:       2 * time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
}

// deviceKey reads the key that signs the known-device cookies from path, making it on first start, so a
// restart doesn't forget the devices (and lock their owners out behind the per-email lock).
func deviceKey(path string) ([]byte, error) {
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		_, _ = rand.Read(key)
		err = os.WriteFile(path, key, 0o600)
	}
	if err == nil && len(key) != 32 {
		err = fmt.Errorf("%s: %d bytes, want 32 (delete it to make a new one, which forgets known devices)", path, len(key))
	}
	return key, err
}

// wire builds kipitid on an open store: the use cases, the API and the web app behind the real-IP and
// security-header middleware, and the auth service to Wait for at shutdown. mailer is nil when email is off.
func wire(ctx context.Context, cfg config.Config, st *sqlite.Store, mailer domain.Mailer, deviceKey []byte, log *slog.Logger) (http.Handler, *auth.Service, error) {
	authSvc := auth.NewService(st, security.NewBcryptHasher(0), mailer, auth.Options{
		SetupToken: cfg.SetupToken, AppURL: cfg.AppURL, Registration: cfg.RegistrationEnabled, DeviceKey: deviceKey,
	}, log)
	if err := authSvc.InitAuth(ctx); err != nil {
		return nil, nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", httpdelivery.New(authSvc, cfg, log))
	mux.Handle("/", app.Handler())
	return httpdelivery.RealIP(cfg.RealIPHeader, cfg.TrustedProxies, log)(httpdelivery.SecureHeaders(mux, cfg.CookieSecure)), authSvc, nil
}
