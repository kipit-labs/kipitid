package accountshttp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With mail on, asking answers {verify: true} and the link's token makes the change, for the account that asked.
func TestEmailChangeRoutes(t *testing.T) {
	a := newApp(t, config{mail: true})
	session := a.setUp(t)
	ask := func(email, password string) *httptest.ResponseRecorder {
		return a.do(req{method: "PUT", path: "/api/me/email", body: `{"email":"` + email + `","password":"` + password + `"}`, cookie: session})
	}
	confirm := func(token string) *httptest.ResponseRecorder {
		return a.do(req{method: "POST", path: "/api/me/email/confirm", body: `{"token":"` + token + `"}`, cookie: session})
	}
	want(t, "wrong password", ask("new@b.c", "nope"), http.StatusBadRequest, "wrong_password")
	want(t, "no body", a.do(req{method: "PUT", path: "/api/me/email", cookie: session}), http.StatusBadRequest, "invalid_body")
	want(t, "no token", a.do(req{method: "POST", path: "/api/me/email/confirm", cookie: session}), http.StatusBadRequest, "invalid_body")
	if w := ask("new@b.c", pw); w.Code != http.StatusAccepted || strings.TrimSpace(w.Body.String()) != `{"verify":true}` {
		t.Fatalf("ask: %d %s", w.Code, w.Body)
	}
	want(t, "wrong token", confirm("nope"), http.StatusBadRequest, "invalid_email_change")
	_, rest, _ := strings.Cut(a.mailer.Sent[0].Body, "http")
	token := tokenOf(strings.Fields(rest)[0])
	if w := confirm(token); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"email":"new@b.c"`) {
		t.Fatalf("confirm: %d %s", w.Code, w.Body)
	}
	want(t, "twice", confirm(token), http.StatusBadRequest, "invalid_email_change")
}

// Each email sent, and each address found taken, counts against the network: no way to flood addresses or to list
// who has an account.
func TestEmailChangeLimit(t *testing.T) {
	a := newApp(t, config{mail: true})
	session := a.setUp(t)
	invite(t, a, session, "ana@b.c")
	ask := func(email string) *httptest.ResponseRecorder {
		return a.do(req{method: "PUT", path: "/api/me/email", body: `{"email":"` + email + `","password":"` + pw + `"}`, cookie: session, remote: "198.51.100.7:1"})
	}
	want(t, "not an address", ask("nope"), http.StatusBadRequest, "invalid_email")
	for i := range 3 {
		if w := ask(fmt.Sprintf("new%d@b.c", i)); w.Code != http.StatusAccepted {
			t.Fatalf("ask %d: %d %s", i, w.Code, w.Body)
		}
	}
	for range 2 {
		want(t, "taken", ask("ana@b.c"), http.StatusConflict, "email_taken")
	}
	want(t, "the sixth", ask("new@b.c"), http.StatusTooManyRequests, "too_many_attempts")
}

func TestEmailChangeWithoutMail(t *testing.T) {
	a := newApp(t, config{})
	session := a.setUp(t)
	w := a.do(req{method: "PUT", path: "/api/me/email", body: `{"email":"new@b.c","password":"` + pw + `"}`, cookie: session})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"email":"new@b.c"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
