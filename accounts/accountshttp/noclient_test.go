package accountshttp_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// public ones too, fails closed, and nothing counts against an empty network.
func TestNoClientAddress(t *testing.T) {
	a := newApp(t, config{mail: true})
	a.setUp(t)
	for _, remote := range []string{"", "@", "not-an-ip", "/run/app.sock", "unix:@"} {
		for _, r := range []struct{ method, path, body string }{
			{"GET", "/api/health", ""},
			{"GET", "/api/auth/state", ""},
			{"POST", "/api/auth/password/forgot", `{"email":"admin@b.c"}`},
			{"POST", "/api/auth/login", `{"email":"admin@b.c","password":"` + pw + `"}`},
			{"POST", "/api/auth/passkey/options", `{}`},
		} {
			hr := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
			hr.Header.Set("Content-Type", "application/json")
			hr.RemoteAddr = remote
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, hr)
			want(t, remote+" "+r.path, w, http.StatusInternalServerError, "internal")
			if cookieOf(w, "_session") != nil {
				t.Errorf("%q signed in", remote)
			}
		}
	}
	a.svc.Wait()
	if len(a.mailer.Sent) != 0 {
		t.Errorf("mailed %d", len(a.mailer.Sent))
	}
}
