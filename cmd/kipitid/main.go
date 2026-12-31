package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
	"github.com/kipit-labs/kipitid/accounts/passkeys"
	"github.com/kipit-labs/kipitid/accounts/security"
	"github.com/kipit-labs/kipitid/accounts/smtp"
	"github.com/kipit-labs/kipitid/internal/config"
	httpdelivery "github.com/kipit-labs/kipitid/internal/delivery/http"
	oidcdelivery "github.com/kipit-labs/kipitid/internal/delivery/oidc"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
	"github.com/kipit-labs/kipitid/internal/infrastructure/federation"
	"github.com/kipit-labs/kipitid/internal/infrastructure/pictures"
	"github.com/kipit-labs/kipitid/internal/infrastructure/poke"
	"github.com/kipit-labs/kipitid/internal/infrastructure/sqlite"
	"github.com/kipit-labs/kipitid/internal/usecase/auth"
	"github.com/kipit-labs/kipitid/internal/usecase/people"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
	"github.com/kipit-labs/kipitid/web/app"
)

// version is set at build time (-ldflags "-X main.version=...").
var version = "dev"

// serveDemo, in the browser's build, takes the place of serve (demo_js.go).
var serveDemo func() error

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

// run serves kipitid, or runs one of its commands.
func run(args []string) error {
	switch strings.Join(args, " ") {
	case "":
		if serveDemo != nil {
			return serveDemo()
		}
		return serve()
	case "secret-key":
		fmt.Println(age.NewIdentity())
		return nil
	case "secret-key --hex":
		fmt.Println(age.NewHexKey())
		return nil
	case "keys rotate":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return rotateKey(context.Background(), cfg, os.Stdout)
	case "epoch new":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return newEpoch(context.Background(), cfg, os.Stdout)
	}
	if len(args) == 2 && args[0] == "recovery-link" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return recoveryLink(context.Background(), cfg, args[1], os.Stdout)
	}
	return errors.New("usage: kipitid [secret-key [--hex] | keys rotate | epoch new | recovery-link <email>]")
}

// recoveryLink prints a recovery link for the account of email, which removes its second factors when used: without
// email, or for the last admin.
func recoveryLink(ctx context.Context, cfg config.Config, email string, out io.Writer) error {
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	svc := auth.NewService(st, security.NewBcryptHasher(0), nil, auth.Options{AppURL: cfg.AppURL}, slog.Default())
	link, err := svc.CommandRecoveryLink(ctx, email)
	if err == nil {
		_, err = fmt.Fprintf(out, "%s\nIt works once, for %s: it removes the account's second factors, then adds a passkey or sets a new password.\n", link, auth.AdminResetTTL)
	}
	return err
}

// newEpoch starts a new epoch of the event log: every app takes a snapshot on its next pull. For the operator, after
// restoring a backup.
func newEpoch(ctx context.Context, cfg config.Config, out io.Writer) error {
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.NewEpoch(ctx); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "new epoch started: every app takes a snapshot on its next pull")
	return err
}

// rotateKey adds a token signing key, which the running server signs with from its next token.
func rotateKey(ctx context.Context, cfg config.Config, out io.Writer) error {
	st, err := sqlite.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer st.Close()
	svc, err := newProvider(cfg, st, slog.Default())
	if err != nil {
		return err
	}
	id, err := svc.RotateKey(ctx)
	if err == nil {
		_, err = fmt.Fprintf(out, "new signing key %s signs from now on; the old one stays published for %s\n", id, provider.KeyGrace)
	}
	return err
}

// newProvider is the OpenID Connect provider's rules, with its signing keys sealed by KIPITID_SECRET_KEY.
func newProvider(cfg config.Config, st *sqlite.Store, log *slog.Logger) (*provider.Service, error) {
	crypt, err := age.New(cfg.SecretKey)
	if err != nil {
		return nil, err
	}
	svc := provider.NewService(st, crypt, cfg.Clients, log)
	if cfg.AdminMFAOptional {
		svc.AdminMFAOptional()
	}
	if cfg.S3 != nil {
		svc.PicturesAt(cfg.AppURL + "/api/pictures/")
	}
	return svc, nil
}

// openMailer connects to the mail server, or returns nil when none is set.
func openMailer(cfg config.Config) (domain.Mailer, error) {
	if cfg.SMTP == nil {
		return nil, nil
	}
	return smtp.New(smtp.Config{Host: cfg.SMTP.Host, Port: cfg.SMTP.Port, Username: cfg.SMTP.Username,
		Password: cfg.SMTP.Password, From: cfg.SMTP.From, Insecure: cfg.SMTP.Insecure, Security: smtp.Auto})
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
	handler, authSvc, err := wire(ctx, cfg, st, mailer, key, time.Now, log)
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
// security-header middleware, and the auth service to Wait for at shutdown. mailer is nil when email is off; now is
// the clock.
func wire(ctx context.Context, cfg config.Config, st *sqlite.Store, mailer domain.Mailer, deviceKey []byte, now func() time.Time,
	log *slog.Logger) (http.Handler, *auth.Service, error) {
	opts := auth.Options{SetupToken: cfg.SetupToken, AppURL: cfg.AppURL, Registration: cfg.RegistrationEnabled, PasswordsOff: cfg.PasswordsOff,
		AdminMFAOptional: cfg.AdminMFAOptional, AuditRetention: cfg.AuditRetention,
		DeviceKey: deviceKey, Now: now,
		Federation: federation.New(nil)}
	// OpenID Connect needs the key its signing keys are sealed with; with it, admins can add apps in the panel.
	var svc *provider.Service
	if cfg.SecretKey != "" {
		var err error
		if svc, err = newProvider(cfg, st, log); err != nil {
			return nil, nil, err
		}
		if err := svc.LoadWorld(ctx); err != nil {
			return nil, nil, err
		}
		opts.Groups, opts.World = svc.Groups, svc.World
	}
	if cfg.SecretKey == "" {
		log.Info("authenticator apps off: no KIPITID_SECRET_KEY to seal their secrets")
	} else {
		secrets, err := age.New(cfg.SecretKey)
		if err != nil {
			return nil, nil, err
		}
		opts.Secrets = secrets
	}
	if cfg.S3 == nil {
		log.Info("pictures off: no KIPITID_S3_ENDPOINT to keep them")
	} else {
		store, err := pictures.NewS3(pictures.Config{Endpoint: cfg.S3.Endpoint, Bucket: cfg.S3.Bucket, AccessKey: cfg.S3.AccessKeyID,
			SecretKey: cfg.S3.SecretAccessKey, Region: cfg.S3.Region})
		if err != nil {
			return nil, nil, err
		}
		opts.Pictures = store
	}
	if pk, err := passkeys.New(cfg.AppURL, "kipitid"); err != nil && cfg.PasswordsOff {
		return nil, nil, fmt.Errorf("KIPITID_PASSWORDS=false needs passkeys, which need KIPITID_APP_URL at a host name: %w", err)
	} else if err != nil {
		log.Warn("passkeys off", "err", err)
	} else {
		opts.Passkeys = pk
	}
	authSvc := auth.NewService(st, security.NewBcryptHasher(cfg.HashCost), mailer, opts, log)
	if err := authSvc.InitAuth(ctx); err != nil {
		return nil, nil, err
	}
	go authSvc.SweepPictures(ctx)
	api := httpdelivery.New(authSvc, cfg, log)
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	mux.Handle("/", app.Handler())
	var handler http.Handler = mux
	// The event log is written and pruned with no app too: one may come.
	clients := func(context.Context) ([]domain.OIDCClient, error) { return cfg.Clients, nil }
	if svc != nil {
		clients = svc.AllClients
	}
	ppl := people.NewService(st, people.Options{Clients: clients, Poker: poke.New(), Now: now, Log: log})
	go ppl.Run(ctx)
	if svc == nil {
		log.Info("OpenID Connect off: no KIPITID_SECRET_KEY to seal its signing keys")
	} else {
		if err := svc.EnsureKey(ctx); err != nil {
			return nil, nil, err
		}
		api.SetGrants(svc)
		api.SetClients(svc)
		if cfg.ProvisionSecret != "" {
			svc.SetProvisionSecret(cfg.ProvisionSecret)
			api.SetProvisions(svc)
		}
		h, err := oidcdelivery.New(svc, authSvc, oidcdelivery.Options{Issuer: cfg.AppURL, SessionToken: api.SessionToken,
			SecureCookies: cfg.CookieSecure, Log: log})
		if err != nil {
			return nil, nil, err
		}
		mux.Handle("/oidc/", h)
		mux.Handle("GET /.well-known/openid-configuration", h)
		log.Info("OpenID Connect on", "issuer", cfg.AppURL, "clients", len(cfg.Clients))
		for _, c := range cfg.Clients {
			if c.Profile == "" {
				log.Warn(fmt.Sprintf(`client %q has no profile: treated as kipit; set "profile": "kipit"`, c.ID))
			}
			if c.SkipConsent {
				log.Info(fmt.Sprintf("client %q skips consent: its grants are recorded at sign-in without asking", c.ID))
			}
		}
		// Served whatever World says now: a kipit app made in the panel or provisioned turns it on (Apps answers as the API
		// until then).
		mux.Handle("/api/v1/", api.Apps(ppl, svc.CheckApp, svc.World, svc.Themed, cfg.AppURL, svc))
		handler = httpdelivery.KickAfterWrites(mux, ppl.Kick)
	}
	return accountshttp.RealIP(accountshttp.Proxies{Header: cfg.RealIPHeader, Trusted: cfg.TrustedProxies,
		HeaderSetting: "KIPITID_REAL_IP_HEADER", TrustedSetting: "KIPITID_TRUSTED_PROXIES"}, log)(httpdelivery.SecureHeaders(handler, cfg.CookieSecure)), authSvc, nil
}
