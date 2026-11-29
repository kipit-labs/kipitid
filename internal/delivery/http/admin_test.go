package http

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// Each audit filter comes from its query parameter; one the server can't use is a 400 the app can translate.
func TestAuditFilters(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	admin := setUp(t, a)
	enroll(t, a, admin)
	for _, c := range []struct {
		query string
		kinds string // the kinds answered, newest first
	}{
		{"", "totp_enabled setup"},
		{"kind=setup,banned", "setup"},
		{"email=ADMIN@B.C&actor=", "totp_enabled setup"},
		{"actor=admin@b.c", ""},
		{"ip=192.0.2.1", "totp_enabled setup"},
		{"ip=198.51.100.1", ""},
		{"from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00%2B02:00", "totp_enabled setup"},
		{"to=2000-01-01T00:00:00Z", ""},
		{"q=" + url.QueryEscape("192.0.2"), "totp_enabled setup"},
		{"q=nobody", ""},
	} {
		w := do(a, req{method: "GET", path: "/api/admin/audit?" + c.query, cookie: admin})
		var evs []domain.AuditEvent
		if err := json.Unmarshal(w.Body.Bytes(), &evs); err != nil || w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.query, w.Code, w.Body)
		}
		kinds := make([]string, len(evs))
		for i, e := range evs {
			kinds[i] = string(e.Kind)
		}
		if got := strings.Join(kinds, " "); got != c.kinds {
			t.Errorf("%s: %q, want %q", c.query, got, c.kinds)
		}
	}
	for _, query := range []string{
		"kind=nope",
		"kind=setup,",
		"email=" + strings.Repeat("a", 255),
		"ip=192.0.2",
		"from=2026-11-01",
		"to=tomorrow",
		"from=2026-11-02T00:00:00Z&to=2026-11-01T00:00:00Z",
		"q=" + strings.Repeat("a", 101),
	} {
		want(t, query, do(a, req{method: "GET", path: "/api/admin/audit?" + query, cookie: admin}), http.StatusBadRequest, "invalid_filter")
	}
}
