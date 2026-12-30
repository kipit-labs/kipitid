package auth

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func (f *fakeRepos) GetBranding(context.Context) (domain.Branding, error) {
	return f.brand, f.err("GetBranding")
}

func (f *fakeRepos) SetBranding(_ context.Context, b domain.Branding) error {
	if err := f.err("SetBranding"); err != nil {
		return err
	}
	b.Logo = f.brand.Logo // kept, as the port says
	f.brand = b
	return nil
}

// An admin names the instance and picks its accents; pages and emails show them.
func TestSetBranding(t *testing.T) {
	e := newEnv(t, true, Options{})
	admin := e.admin(t)
	if st, _ := e.svc.AuthState(ctx, ""); st.Branding != (domain.Branding{}) {
		t.Errorf("unbranded: %+v", st.Branding)
	}
	b, err := e.svc.SetBranding(ctx, admin, domain.Branding{Name: "  Acme ID ", Accent: "#0B5394", AccentDark: " #6fa8dc", Tint: "#4C566A ",
		Radius: "large", Font: "serif", Density: "compact"})
	want := domain.Branding{Name: "Acme ID", Accent: "#0b5394", AccentDark: "#6fa8dc", Tint: "#4c566a", Radius: "large", Font: "serif", Density: "compact"}
	if err != nil || b != want {
		t.Fatalf("set %+v, %v", b, err)
	}
	if st, _ := e.svc.AuthState(ctx, ""); st.Branding != want {
		t.Errorf("state %+v", st.Branding)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditBrandingChanged || ev.Actor != admin.Email || ev.Detail != "Acme ID #0b5394 #6fa8dc #4c566a large serif compact" {
		t.Errorf("audit %+v", ev)
	}
	if err := e.svc.RequestPasswordReset(ctx, admin.Email); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := e.mailer.Sent[len(e.mailer.Sent)-1]; m.Subject != "Reset your password" || !strings.Contains(m.Body, "your Acme ID account") || strings.Contains(m.Body, "kipitid account") {
		t.Errorf("email %+v", m)
	}
	// Each part may go back to kipitid's own.
	if b, err := e.svc.SetBranding(ctx, admin, domain.Branding{Name: "Acme ID"}); err != nil || b != (domain.Branding{Name: "Acme ID"}) {
		t.Errorf("accents back to kipitid's: %+v, %v", b, err)
	}
}

func TestSetBrandingRefused(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	member, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.SetBranding(ctx, member, domain.Branding{Name: "Mine"})
	is(t, "a member", err, ErrNotAdmin)
	for name, c := range map[string]struct {
		b    domain.Branding
		want error
	}{
		"a long name":                   {domain.Branding{Name: strings.Repeat("é", maxBrandName+1)}, ErrInvalidBrandName},
		"a name on two lines":           {domain.Branding{Name: "Acme\r\nBcc: x@y.z"}, ErrInvalidBrandName},
		"a colour name":                 {domain.Branding{Accent: "red"}, ErrInvalidAccent},
		"CSS":                           {domain.Branding{AccentDark: "#fff;}body{display:none"}, ErrInvalidAccent},
		"three digits":                  {domain.Branding{Accent: "#c1f"}, ErrInvalidAccent},
		"light, too pale for white":     {domain.Branding{Accent: "#ff4fa3"}, ErrAccentUnreadable},
		"dark, too dark for its cards":  {domain.Branding{AccentDark: "#c81e6f"}, ErrAccentUnreadable},
		"a tint that isn't a colour":    {domain.Branding{Tint: "grey"}, ErrInvalidTheme},
		"unknown corners":               {domain.Branding{Radius: "huge"}, ErrInvalidTheme},
		"an unknown font":               {domain.Branding{Font: "'Comic Sans'"}, ErrInvalidTheme},
		"an unknown density":            {domain.Branding{Density: "airy"}, ErrInvalidTheme},
		"a storage failure is no fault": {domain.Branding{Name: "ok"}, errStorage},
	} {
		e.repos.Fail["SetBranding"] = name == "a storage failure is no fault"
		_, err := e.svc.SetBranding(ctx, admin, c.b)
		is(t, name, err, c.want)
	}
	if e.repos.brand != (domain.Branding{}) {
		t.Errorf("kept %+v", e.repos.brand)
	}
	// kipitid's own rose passes, in both themes.
	e.repos.Fail["SetBranding"] = false
	if _, err := e.svc.SetBranding(ctx, admin, domain.Branding{Accent: "#c81e6f", AccentDark: "#ff4fa3"}); err != nil {
		t.Errorf("kipitid's rose: %v", err)
	}
}

// Unreadable storage shows kipitid's own: no page or email waits on it.
func TestBrandingUnavailable(t *testing.T) {
	e := newEnv(t, true, Options{})
	admin := e.admin(t)
	e.repos.brand = domain.Branding{Name: "Acme"}
	e.repos.Fail["GetBranding"] = true
	if st, err := e.svc.AuthState(ctx, ""); err != nil || st.Branding != (domain.Branding{}) {
		t.Errorf("state %+v, %v", st.Branding, err)
	}
	_ = e.svc.RequestPasswordReset(ctx, admin.Email)
	e.svc.Wait()
	if m := e.mailer.Sent[len(e.mailer.Sent)-1]; !strings.Contains(m.Body, "your kipitid account") {
		t.Errorf("email %+v", m)
	}
}

func TestContrast(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want float64
	}{{"#000000", "#ffffff", 21}, {"#ffffff", "#ffffff", 1}, {"#c81e6f", "#ffffff", 5.4}, {"#ff4fa3", "#171717", 5.9}} {
		if got := contrast(c.a, c.b); math.Abs(got-c.want) > 0.05 {
			t.Errorf("contrast(%s, %s) = %.2f, want %.1f", c.a, c.b, got, c.want)
		}
	}
}
