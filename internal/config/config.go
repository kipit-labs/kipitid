// Package config reads kipitid's settings from KIPITID_* environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/infrastructure/age"
)

type Config struct {
	// Addr is the HTTP listen address for the app and API.
	Addr string
	// DataDir holds the SQLite database. Must be on a local disk (never NFS/SMB).
	DataDir string
	// LogLevel is one of debug, info, warn, error.
	LogLevel string
	// SetupToken, if set, replaces the random token printed on first start that is required to create the admin.
	SetupToken string
	// RegistrationEnabled lets anyone create an account once the admin exists. Off, only invites let people in.
	RegistrationEnabled bool
	// PasswordsOff makes the instance passkey-only (KIPITID_PASSWORDS=false): accounts sign in and are made with a
	// passkey or a provider. Password hashes are kept, unused.
	PasswordsOff bool
	// AuditRetention is how long the audit log is kept (KIPITID_AUDIT_RETENTION_DAYS); accounts.KeepAudit for ever.
	AuditRetention time.Duration
	// AdminMFAOptional lets admins without a second factor act as admins (KIPITID_ADMIN_MFA=false).
	AdminMFAOptional bool
	// AppURL is the public URL, used in the links kipitid hands out.
	AppURL string
	// CookieSecure marks the cookies Secure (__Host-) and turns on HSTS: on by default when AppURL is https.
	CookieSecure bool
	// RealIPHeader is the header a reverse proxy puts the client IP in, e.g. CF-Connecting-IP; read only on
	// requests from TrustedProxies.
	RealIPHeader   string
	TrustedProxies []netip.Prefix
	// SMTP is nil without a mail server: admins then copy password and invite links by hand.
	SMTP *SMTP
	// S3 is where the people's pictures go; nil turns them off.
	S3 *S3
	// Clients are the apps signing in through kipitid (KIPITID_CLIENTS); none turns OpenID Connect off.
	Clients []domain.OIDCClient
	// SecretKey is the age identity (AGE-SECRET-KEY-1…, or its 32 bytes as 64 hex characters) sealing the token
	// signing keys and the authenticator apps' secrets, required with Clients; without it, authenticator apps are off.
	SecretKey string
	// ProvisionSecret lets a tool holding kipitid's environment (kipitiny) make and delete its apps' clients
	// (/api/provision/clients); "" turns those routes off.
	ProvisionSecret string

	// Version is the running build (set by main, not the environment).
	Version string
	// HashCost is bcrypt's, 0 its default: the website's demo's, never the environment's.
	HashCost int
}

// S3 is an S3-compatible bucket (KIPITID_S3_*).
type S3 struct{ Endpoint, Bucket, AccessKeyID, SecretAccessKey, Region string }

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	// From is the sender, optionally with a display name: "kipitid <id@example.com>".
	From string
	// Insecure allows a server without STARTTLS that isn't on localhost.
	Insecure bool
}

// MinProvisionSecret is the shortest KIPITID_PROVISION_SECRET taken.
const MinProvisionSecret = 32

func Load() (Config, error) {
	addr := env("KIPITID_ADDR", ":8080")
	_, port, _ := net.SplitHostPort(addr)
	appURL := strings.TrimRight(env("KIPITID_APP_URL", "http://localhost:"+port), "/")
	c := Config{
		Addr:                addr,
		DataDir:             env("KIPITID_DATA_DIR", "/data"),
		LogLevel:            env("KIPITID_LOG_LEVEL", "info"),
		SetupToken:          env("KIPITID_SETUP_TOKEN", ""),
		RegistrationEnabled: env("KIPITID_REGISTRATION_ENABLED", "false") == "true",
		PasswordsOff:        env("KIPITID_PASSWORDS", "true") == "false",
		AdminMFAOptional:    env("KIPITID_ADMIN_MFA", "true") == "false",
		AppURL:              appURL,
		CookieSecure:        env("KIPITID_COOKIE_SECURE", strconv.FormatBool(strings.HasPrefix(appURL, "https://"))) == "true",
		RealIPHeader:        strings.TrimSpace(env("KIPITID_REAL_IP_HEADER", "")),
		TrustedProxies:      prefixes(env("KIPITID_TRUSTED_PROXIES", "")),
	}
	if c.RealIPHeader != "" && len(c.TrustedProxies) == 0 {
		return c, errors.New("KIPITID_REAL_IP_HEADER needs KIPITID_TRUSTED_PROXIES: the proxies allowed to set it")
	}
	days, err := strconv.Atoi(env("KIPITID_AUDIT_RETENTION_DAYS", "365"))
	if err != nil || days < 0 || days > 36500 {
		return c, errors.New("KIPITID_AUDIT_RETENTION_DAYS must be a number of days, or 0 to keep the audit log for ever")
	}
	if c.AuditRetention = time.Duration(days) * 24 * time.Hour; days == 0 {
		c.AuditRetention = accounts.KeepAudit
	}
	if c.Clients, err = clients(env("KIPITID_CLIENTS", "")); err != nil {
		return c, err
	}
	c.SecretKey = strings.TrimSpace(env("KIPITID_SECRET_KEY", ""))
	if len(c.Clients) > 0 && c.SecretKey == "" {
		return c, errors.New("KIPITID_CLIENTS needs KIPITID_SECRET_KEY, which seals the token signing keys: make one with `kipitid secret-key`")
	}
	if c.SecretKey != "" {
		if _, err := age.New(c.SecretKey); err != nil {
			return c, err
		}
	}
	c.ProvisionSecret = strings.TrimSpace(env("KIPITID_PROVISION_SECRET", ""))
	if c.ProvisionSecret != "" && len(c.ProvisionSecret) < MinProvisionSecret {
		return c, fmt.Errorf("KIPITID_PROVISION_SECRET needs at least %d characters", MinProvisionSecret)
	}
	if c.ProvisionSecret != "" && c.SecretKey == "" {
		return c, errors.New("KIPITID_PROVISION_SECRET needs KIPITID_SECRET_KEY: apps sign in through OpenID Connect, which needs it")
	}
	if endpoint := strings.TrimRight(env("KIPITID_S3_ENDPOINT", ""), "/"); endpoint != "" {
		c.S3 = &S3{Endpoint: endpoint, Bucket: env("KIPITID_S3_BUCKET", "kipitid"), AccessKeyID: env("KIPITID_S3_ACCESS_KEY_ID", ""),
			SecretAccessKey: env("KIPITID_S3_SECRET_ACCESS_KEY", ""), Region: env("KIPITID_S3_REGION", "us-east-1")}
		if c.S3.AccessKeyID == "" || c.S3.SecretAccessKey == "" {
			return c, errors.New("KIPITID_S3_ENDPOINT needs KIPITID_S3_ACCESS_KEY_ID and KIPITID_S3_SECRET_ACCESS_KEY")
		}
	}
	if host := env("KIPITID_SMTP_HOST", ""); host != "" {
		port, err := strconv.Atoi(env("KIPITID_SMTP_PORT", "587"))
		if err != nil || port < 1 || port > 65535 {
			return c, errors.New("KIPITID_SMTP_PORT must be a port number")
		}
		c.SMTP = &SMTP{Host: host, Port: port, Username: env("KIPITID_SMTP_USERNAME", ""),
			Password: env("KIPITID_SMTP_PASSWORD", ""), From: env("KIPITID_SMTP_FROM", ""),
			Insecure: env("KIPITID_SMTP_INSECURE", "false") == "true"}
		if c.SMTP.From == "" {
			return c, errors.New("KIPITID_SMTP_FROM is required with KIPITID_SMTP_HOST")
		}
	}
	return c, nil
}

func (c Config) DBPath() string {
	return filepath.Join(c.DataDir, "kipitid.db")
}

// prefixes parses a comma-separated list of CIDRs or addresses, skipping invalid entries.
func prefixes(list string) []netip.Prefix {
	var out []netip.Prefix
	for _, f := range strings.Split(list, ",") {
		f = strings.TrimSpace(f)
		if p, err := netip.ParsePrefix(f); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(f); err == nil {
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		}
	}
	return out
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
