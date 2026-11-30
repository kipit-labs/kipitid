package http

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/config"
)

// With email, sign-up answers 202 whatever the address and mails a link; the link makes the account, signed in, once.
// Without email, sign-up makes the account at once.
func TestSignUpRoutes(t *testing.T) {
	m := &mails{}
	a := newAPI(t, config.Config{RegistrationEnabled: true}, m)
	setUp(t, a)
	register := func(email string) {
		t.Helper()
		w := do(a, req{method: "POST", path: "/api/auth/register", body: `{"email":"` + email + `","name":"Zoé","username":"zoe","password":"` + pw + `"}`})
		a.auth.Wait()
		if w.Code != http.StatusAccepted || strings.TrimSpace(w.Body.String()) != `{"verify":true}` || len(w.Result().Cookies()) != 0 {
			t.Fatalf("register %s: %d %s", email, w.Code, w.Body)
		}
	}
	register("admin@b.c")
	register("zoe@b.c")
	if len(m.sent) != 2 || !strings.HasPrefix(m.sent[0], "admin@b.c\n") || !strings.HasPrefix(m.sent[1], "zoe@b.c\n") {
		t.Fatalf("sent %q", m.sent)
	}
	_, fragment, _ := strings.Cut(m.sent[1], "/verify-email#token=")
	token, err := url.QueryUnescape(strings.Fields(fragment)[0])
	if err != nil {
		t.Fatal(err)
	}
	verify := func() req {
		return req{method: "POST", path: "/api/auth/register/verify", body: `{"token":"` + token + `"}`}
	}
	w := do(a, verify())
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"emailVerifiedAt"`) {
		t.Fatalf("verify: %d %s", w.Code, w.Body)
	}
	sessionOf(t, w)
	want(t, "twice", do(a, verify()), http.StatusBadRequest, "invalid_signup")
	want(t, "bad email", do(a, req{method: "POST", path: "/api/auth/register", body: `{"email":"nope","name":"Zoé","username":"zoe","password":"` + pw + `"}`}),
		http.StatusBadRequest, "invalid_email")

	// Each sign-up mails someone: five per network per quarter of an hour, like a forgotten password.
	limited := newAPI(t, config.Config{RegistrationEnabled: true}, &mails{})
	setUp(t, limited)
	for i := range 5 {
		if w := do(limited, req{method: "POST", path: "/api/auth/register", body: fmt.Sprintf(`{"email":"a%d@b.c","name":"A","username":"user%d","password":"%s"}`, i, i, pw)}); w.Code != http.StatusAccepted {
			t.Fatalf("sign-up %d: %d %s", i, w.Code, w.Body)
		}
	}
	want(t, "6th", do(limited, req{method: "POST", path: "/api/auth/register", body: `{"email":"b@b.c","name":"B","username":"bee","password":"` + pw + `"}`}),
		http.StatusTooManyRequests, "too_many_attempts")
	limited.auth.Wait()

	off := newAPI(t, config.Config{RegistrationEnabled: true}, nil)
	setUp(t, off)
	w = do(off, req{method: "POST", path: "/api/auth/register", body: `{"email":"zoe@b.c","name":"Zoé","username":"zoe","password":"` + pw + `"}`})
	if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), "emailVerifiedAt") {
		t.Fatalf("register without email: %d %s", w.Code, w.Body)
	}
	sessionOf(t, w)
}
