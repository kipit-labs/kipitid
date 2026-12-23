package config

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

func TestPrefixes(t *testing.T) {
	got := prefixes("10.42.0.0/16, 127.0.0.1,junk, ::1")
	want := []netip.Prefix{
		netip.MustParsePrefix("10.42.0.0/16"),
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("::1/128"),
	}
	if !slices.Equal(got, want) {
		t.Errorf("prefixes = %v, want %v", got, want)
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("KIPITID_ADDR", ":9090")
	c, err := Load()
	if err != nil || c.AppURL != "http://localhost:9090" || c.SMTP != nil || c.S3 != nil || c.RegistrationEnabled || c.DBPath() != "/data/kipitid.db" {
		t.Errorf("defaults = %+v (%v)", c, err)
	}
	t.Setenv("KIPITID_REAL_IP_HEADER", "CF-Connecting-IP")
	if _, err := Load(); err == nil {
		t.Error("a real IP header without trusted proxies was accepted")
	}
}

func TestAuditRetention(t *testing.T) {
	for v, want := range map[string]time.Duration{"": 365 * 24 * time.Hour, "30": 30 * 24 * time.Hour, "0": accounts.KeepAudit} {
		t.Setenv("KIPITID_AUDIT_RETENTION_DAYS", v)
		if c, err := Load(); err != nil || c.AuditRetention != want {
			t.Errorf("%q: %v, %v", v, c.AuditRetention, err)
		}
	}
	for _, v := range []string{"-1", "1y", "999999999999"} {
		t.Setenv("KIPITID_AUDIT_RETENTION_DAYS", v)
		if _, err := Load(); err == nil {
			t.Errorf("%q was accepted", v)
		}
	}
}

// Only a plain false drops the admins' second factor: a typo keeps it.
func TestAdminMFA(t *testing.T) {
	for v, optional := range map[string]bool{"": false, "true": false, "no": false, "False": false, "false": true} {
		t.Setenv("KIPITID_ADMIN_MFA", v)
		if c, err := Load(); err != nil || c.AdminMFAOptional != optional {
			t.Errorf("%q: optional %v, %v", v, c.AdminMFAOptional, err)
		}
	}
}

// Served over HTTPS, the cookies are Secure (and HSTS on) unless turned off on purpose.
func TestCookieSecureFollowsAppURL(t *testing.T) {
	for _, c := range []struct {
		url, secure string
		want        bool
	}{
		{"http://localhost:8080", "", false},
		{"https://id.example.com", "", true},
		{"https://id.example.com", "false", false},
		{"http://localhost:8080", "true", true},
	} {
		t.Setenv("KIPITID_APP_URL", c.url)
		t.Setenv("KIPITID_COOKIE_SECURE", c.secure)
		if got, _ := Load(); got.CookieSecure != c.want {
			t.Errorf("%s, %q: secure %v", c.url, c.secure, got.CookieSecure)
		}
	}
}

func TestLoadSMTP(t *testing.T) {
	t.Setenv("KIPITID_SMTP_HOST", "mailpit")
	if _, err := Load(); err == nil {
		t.Error("SMTP without a sender was accepted")
	}
	t.Setenv("KIPITID_SMTP_FROM", "kipitid <id@example.com>")
	c, err := Load()
	if err != nil || c.SMTP == nil || c.SMTP.Port != 587 || c.SMTP.From != "kipitid <id@example.com>" || c.SMTP.Insecure {
		t.Fatalf("smtp = %+v, %v", c.SMTP, err)
	}
	t.Setenv("KIPITID_SMTP_INSECURE", "true")
	if c, _ := Load(); !c.SMTP.Insecure {
		t.Error("KIPITID_SMTP_INSECURE ignored")
	}
	t.Setenv("KIPITID_SMTP_PORT", "smtp")
	if _, err := Load(); err == nil {
		t.Error("a bad port was accepted")
	}
}

// KIPITID_SECRET_KEY is checked at start, in either form, whether or not clients need it.
func TestLoadSecretKey(t *testing.T) {
	const hexKey = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"
	for _, c := range []struct {
		name, key string
		ok        bool
	}{
		{"none", "", true},
		{"age key", "AGE-SECRET-KEY-1QYPQXPQ9QCRSSZG2PVXQ6RS0ZQG3YYC5Z5TPWXQERGD3C8G7RUSQGPQYEE", true},
		{"hex", hexKey, true},
		{"hex with spaces around", " " + hexKey + "\n", true},
		{"wrong length", hexKey[:60], false},
		{"not hex", strings.Repeat("z", 64), false},
		{"mixed case", "AB" + hexKey[2:], false},
		{"zeros", strings.Repeat("0", 64), false},
		{"not a key", "AGE-SECRET-KEY-1X", false},
	} {
		t.Setenv("KIPITID_SECRET_KEY", c.key)
		_, err := Load()
		if c.ok != (err == nil) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "KIPITID_SECRET_KEY") {
			t.Errorf("%s: %v doesn't name the setting", c.name, err)
		}
	}
}

// KIPITID_PROVISION_SECRET is long enough to resist guessing, and needs OpenID Connect on.
func TestLoadProvisionSecret(t *testing.T) {
	const key = "AGE-SECRET-KEY-1QYPQXPQ9QCRSSZG2PVXQ6RS0ZQG3YYC5Z5TPWXQERGD3C8G7RUSQGPQYEE"
	long := strings.Repeat("p", MinProvisionSecret)
	for _, c := range []struct {
		name, secret, key string
		ok                bool
	}{
		{"none", "", "", true},
		{"set", long, key, true},
		{"spaces around", " " + long + "\n", key, true},
		{"short", long[1:], key, false},
		{"without a secret key", long, "", false},
	} {
		t.Setenv("KIPITID_PROVISION_SECRET", c.secret)
		t.Setenv("KIPITID_SECRET_KEY", c.key)
		cfg, err := Load()
		if c.ok != (err == nil) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "KIPITID_PROVISION_SECRET") {
			t.Errorf("%s: %v doesn't name the setting", c.name, err)
		}
		if c.ok && cfg.ProvisionSecret != strings.TrimSpace(c.secret) {
			t.Errorf("%s: secret = %q", c.name, cfg.ProvisionSecret)
		}
	}
}

func TestLoadS3(t *testing.T) {
	t.Setenv("KIPITID_S3_ENDPOINT", "http://rustfs:9000/")
	if _, err := Load(); err == nil {
		t.Error("a bucket without its keys was accepted")
	}
	t.Setenv("KIPITID_S3_ACCESS_KEY_ID", "id")
	t.Setenv("KIPITID_S3_SECRET_ACCESS_KEY", "secret")
	c, err := Load()
	if err != nil || c.S3 == nil || *c.S3 != (S3{Endpoint: "http://rustfs:9000", Bucket: "kipitid", AccessKeyID: "id", SecretAccessKey: "secret", Region: "us-east-1"}) {
		t.Errorf("s3 = %+v, %v", c.S3, err)
	}
}
