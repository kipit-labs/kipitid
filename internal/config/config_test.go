package config

import (
	"net/netip"
	"slices"
	"testing"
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
	if err != nil || c.AppURL != "http://localhost:9090" || c.SMTP != nil || c.RegistrationEnabled || c.DBPath() != "/data/kipitid.db" {
		t.Errorf("defaults = %+v (%v)", c, err)
	}
	t.Setenv("KIPITID_REAL_IP_HEADER", "CF-Connecting-IP")
	if _, err := Load(); err == nil {
		t.Error("a real IP header without trusted proxies was accepted")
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
