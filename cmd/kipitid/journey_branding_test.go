package main

import (
	"net/http"
	"strings"
	"testing"
)

// The admin names the server and picks its accents and theme: every page has them from the public state, and emails say the
// name. Accents hard to read in their theme are refused, and members can't change any of it.
func TestJourneyBranding(t *testing.T) {
	app := newTestApp(t, withMail)
	admin := app.setUp(t)
	bo := app.join(t, admin, "bo@kipitid.test", "Bo")
	acme := map[string]string{"name": "Acme ID", "accent": "#0b5394", "accentDark": "#6fa8dc", "tint": "#4c566a", "radius": "large", "font": "serif",
		"density": "compact"}
	want(t, "a member", bo.do("PUT", "/api/admin/branding", acme, nil), http.StatusForbidden, "admin_only")
	want(t, "a pale accent", admin.do("PUT", "/api/admin/branding", map[string]string{"accent": "#ff4fa3"}, nil), http.StatusBadRequest, "accent_unreadable")
	want(t, "a made-up font", admin.do("PUT", "/api/admin/branding", map[string]string{"font": "Papyrus"}, nil), http.StatusBadRequest, "invalid_theme")
	var saved map[string]string
	want(t, "brand", admin.do("PUT", "/api/admin/branding", acme, &saved), http.StatusOK)
	var st struct{ Branding map[string]string }
	app.client(t).do("GET", "/api/auth/state", nil, &st)
	for k, v := range acme {
		if st.Branding[k] != v || saved[k] != v {
			t.Errorf("%s: state %q, saved %q", k, st.Branding[k], saved[k])
		}
	}
	want(t, "forgot", app.client(t).do("POST", "/api/auth/password/forgot", map[string]string{"email": "bo@kipitid.test"}, nil), http.StatusNoContent)
	app.wait()
	if m := app.mail.sent[len(app.mail.sent)-1]; !strings.Contains(m.body, "your Acme ID account") {
		t.Errorf("email %+v", m)
	}
	if !has(audit(t, admin), "branding_changed", "") {
		t.Error("no branding_changed event")
	}
}
