package accountshttp_test

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

func TestRealIP(t *testing.T) {
	cluster := []netip.Prefix{netip.MustParsePrefix("10.42.0.0/16")}
	tests := []struct {
		name    string
		header  string
		remote  string
		headers map[string][]string
		want    string
	}{
		{"no header configured keeps the socket", "", "1.2.3.4:5", map[string][]string{"CF-Connecting-IP": {"6.6.6.6"}}, "1.2.3.4:5"},
		{"trusted proxy's header", "CF-Connecting-IP", "10.42.0.5:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "1.1.1.1"},
		{"untrusted peer cannot pick its IP", "CF-Connecting-IP", "8.8.8.8:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "8.8.8.8:1234"},
		{"invalid header keeps the socket", "CF-Connecting-IP", "10.42.0.5:1234", map[string][]string{"CF-Connecting-IP": {"nope"}}, "10.42.0.5:1234"},
		{"repeated single-value header rejected", "X-Real-IP", "10.42.0.5:1234", map[string][]string{"X-Real-IP": {"1.1.1.1", "2.2.2.2"}}, "10.42.0.5:1234"},
		{"forwarded-for takes the hop before the proxies", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"6.6.6.6, 1.1.1.1, 10.42.0.9"}}, "1.1.1.1"},
		{"forwarded-for with only proxies", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"10.42.0.8"}}, "10.42.0.5:1234"},
		{"forwarded-for with garbage", "X-Forwarded-For", "10.42.0.5:1234",
			map[string][]string{"X-Forwarded-For": {"1.1.1.1, junk"}}, "10.42.0.5:1234"},
		{"IPv4-mapped peer is trusted", "CF-Connecting-IP", "[::ffff:10.42.0.5]:1234", map[string][]string{"CF-Connecting-IP": {"1.1.1.1"}}, "1.1.1.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.RemoteAddr = tt.remote
			for k, vs := range tt.headers {
				for _, v := range vs {
					r.Header.Add(k, v)
				}
			}
			var got string
			accountshttp.RealIP(accountshttp.Proxies{Header: tt.header, Trusted: cluster}, slog.New(slog.NewTextHandler(io.Discard, nil)))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.RemoteAddr
			})).ServeHTTP(httptest.NewRecorder(), r)
			if got != tt.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tt.want)
			}
		})
	}
}

// A proxy the app isn't told about makes every client one IP in the limits and the log; a trusted range that covers
// the internet lets anyone pick their IP. Both are said at once in the logs.
func TestRealIPWarnings(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	h := accountshttp.RealIP(accountshttp.Proxies{HeaderSetting: "KIPITFIT_REAL_IP_HEADER"}, log)(http.NotFoundHandler())
	for range 3 {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("X-Forwarded-For", "198.51.100.1")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if n := strings.Count(buf.String(), "KIPITFIT_REAL_IP_HEADER"); n != 1 {
		t.Errorf("%d warnings about the proxy: %s", n, buf.String())
	}
	for prefix, wide := range map[string]bool{"0.0.0.0/0": true, "::/0": true, "8.0.0.0/7": true, "10.0.0.0/8": false,
		"2001:db8::/32": false, "127.0.0.1/32": false} {
		buf.Reset()
		accountshttp.RealIP(accountshttp.Proxies{Header: "X-Forwarded-For", Trusted: []netip.Prefix{netip.MustParsePrefix(prefix)},
			TrustedSetting: "KIPITFIT_TRUSTED_PROXIES"}, log)
		if strings.Contains(buf.String(), "level=WARN") != wide || wide && !strings.Contains(buf.String(), "KIPITFIT_TRUSTED_PROXIES") {
			t.Errorf("%s: wide %v, logged %q", prefix, wide, buf.String())
		}
	}
}
