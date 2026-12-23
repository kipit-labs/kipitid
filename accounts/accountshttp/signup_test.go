package accountshttp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// An invite's page asks which email it is for with the token in the body, never the URL; a wrong token counts
// against the network like a wrong password, so the preview is no way to guess tokens.
func TestPreviewInvite(t *testing.T) {
	a := newApp(t, config{})
	admin := a.user(t, a.setUp(t))
	inv, err := a.svc.CreateInvite(ctx, admin, "ana@b.c", false)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(inv.Link)
	preview := func(body, remote string) *httptest.ResponseRecorder {
		return a.do(req{method: "POST", path: "/api/invites/preview", body: body, remote: remote})
	}
	ok := `{"token":"` + token + `"}`
	w := preview(ok, "")
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"email":"ana@b.c"}` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("preview: %d %s %v", w.Code, w.Body, w.Header())
	}
	want(t, "no body", a.do(req{method: "POST", path: "/api/invites/preview?token=" + url.QueryEscape(token), remote: "198.51.100.1:1234"}), http.StatusBadRequest, "invalid_body")
	want(t, "cross-origin", a.do(req{method: "POST", path: "/api/invites/preview", body: ok, header: map[string]string{"Origin": "https://evil.example"}}),
		http.StatusForbidden, "cross_origin")
	for i := range 10 {
		want(t, fmt.Sprint("guess ", i), preview(fmt.Sprintf(`{"token":"guess%d"}`, i), ""), http.StatusBadRequest, "invalid_invite")
	}
	want(t, "after 10 guesses, even the right token", preview(ok, ""), http.StatusTooManyRequests, "too_many_attempts")
	if w := preview(ok, "203.0.113.9:1234"); w.Code != http.StatusOK {
		t.Errorf("another network: %d %s", w.Code, w.Body)
	}

	// An invite whose email got an account since is a right token: it counts for nothing against the network.
	first, _ := a.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	second, _ := a.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	if _, _, err := a.svc.AcceptInvite(ctx, tokenOf(first.Link), "Bo", "bo.b", "a long enough password"); err != nil {
		t.Fatal(err)
	}
	taken := `{"token":"` + tokenOf(second.Link) + `"}`
	for i := range 11 {
		want(t, fmt.Sprint("taken ", i), preview(taken, "192.0.2.50:1234"), http.StatusConflict, "email_taken")
	}
	want(t, "a guess after them", preview(`{"token":"guess"}`, "192.0.2.50:1234"), http.StatusBadRequest, "invalid_invite")
}

// An admin invites, lists and deletes invites; the invited person makes their account with it, signed in.
func TestInviteRoutes(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	a.enroll(t, admin)
	var inv accounts.InviteLink
	w := a.do(req{method: "POST", path: "/api/admin/invites", body: `{"email":"ana@b.c"}`, cookie: admin})
	if json.Unmarshal(w.Body.Bytes(), &inv) != nil || w.Code != http.StatusCreated || inv.Link == "" {
		t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	other := a.do(req{method: "POST", path: "/api/admin/invites", body: `{"email":"bo@b.c"}`, cookie: admin})
	var list []accounts.Invite
	if w := a.do(req{method: "GET", path: "/api/admin/invites", cookie: admin}); json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 2 {
		t.Fatalf("list: %s", w.Body)
	}
	var bo accounts.InviteLink
	_ = json.Unmarshal(other.Body.Bytes(), &bo)
	if w := a.do(req{method: "DELETE", path: "/api/admin/invites/" + bo.ID, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "POST", path: "/api/invites/accept", body: `{"token":"` + tokenOf(inv.Link) + `","name":"Ana","username":"ana","password":"` + pw + `"}`})
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"email":"ana@b.c"`) {
		t.Fatalf("accept: %d %s", w.Code, w.Body)
	}
	sessionOf(t, w)
	want(t, "deleted", a.do(req{method: "POST", path: "/api/invites/accept", body: `{"token":"` + tokenOf(bo.Link) + `","name":"Bo","username":"bobo","password":"` + pw + `"}`}),
		http.StatusBadRequest, "invalid_invite")
}

// With email, sign-up answers 202 whatever the address and mails a link; the link makes the account, signed in, once.
// Without email, sign-up makes the account at once.
func TestSignUpRoutes(t *testing.T) {
	a := newApp(t, config{mail: true, opts: accounts.Options[user]{Registration: true}})
	a.setUp(t)
	register := func(email string) {
		t.Helper()
		w := a.do(req{method: "POST", path: "/api/auth/register", body: `{"email":"` + email + `","name":"Zoé","username":"zoe","password":"` + pw + `"}`})
		a.svc.Wait()
		if w.Code != http.StatusAccepted || strings.TrimSpace(w.Body.String()) != `{"verify":true}` || len(w.Result().Cookies()) != 0 {
			t.Fatalf("register %s: %d %s", email, w.Code, w.Body)
		}
	}
	register("admin@b.c")
	register("zoe@b.c")
	if len(a.mailer.Sent) != 2 || a.mailer.Sent[0].To != "admin@b.c" || a.mailer.Sent[1].To != "zoe@b.c" {
		t.Fatalf("sent %q", a.mailer.Sent)
	}
	_, fragment, _ := strings.Cut(a.mailer.Sent[1].Body, "/verify-email#token=")
	token, err := url.QueryUnescape(strings.Fields(fragment)[0])
	if err != nil {
		t.Fatal(err)
	}
	verify := func() req {
		return req{method: "POST", path: "/api/auth/register/verify", body: `{"token":"` + token + `"}`}
	}
	w := a.do(verify())
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"emailVerifiedAt"`) {
		t.Fatalf("verify: %d %s", w.Code, w.Body)
	}
	sessionOf(t, w)
	want(t, "twice", a.do(verify()), http.StatusBadRequest, "invalid_signup")
	want(t, "bad email", a.do(req{method: "POST", path: "/api/auth/register", body: `{"email":"nope","name":"Zoé","username":"zoe","password":"` + pw + `"}`}),
		http.StatusBadRequest, "invalid_email")

	// Each sign-up mails someone: ten per network an hour.
	limited := newApp(t, config{mail: true, opts: accounts.Options[user]{Registration: true}})
	limited.setUp(t)
	for i := range 10 {
		if w := limited.do(req{method: "POST", path: "/api/auth/register", body: fmt.Sprintf(`{"email":"a%d@b.c","name":"A","username":"user%d","password":"%s"}`, i, i, pw)}); w.Code != http.StatusAccepted {
			t.Fatalf("sign-up %d: %d %s", i, w.Code, w.Body)
		}
	}
	want(t, "11th", limited.do(req{method: "POST", path: "/api/auth/register", body: `{"email":"b@b.c","name":"B","username":"bee","password":"` + pw + `"}`}),
		http.StatusTooManyRequests, "too_many_attempts")

	off := newApp(t, config{opts: accounts.Options[user]{Registration: true}})
	off.setUp(t)
	w = off.do(req{method: "POST", path: "/api/auth/register", body: `{"email":"zoe@b.c","name":"Zoé","username":"zoe","password":"` + pw + `"}`})
	if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), "emailVerifiedAt") {
		t.Fatalf("register without email: %d %s", w.Code, w.Body)
	}
	sessionOf(t, w)
}

// A password reset link sets the password and signs in; the account's other routes change it, list and end its
// sessions, and delete it.
func TestPasswordAndSessionRoutes(t *testing.T) {
	a := newApp(t, config{mail: true})
	admin := a.setUp(t)
	a.enroll(t, admin)
	var link struct {
		Link      string
		EmailSent bool
	}
	ana := invite(t, a, admin, "ana@b.c")
	w := a.do(req{method: "POST", path: "/api/admin/users/" + a.user(t, ana).ID + "/password-link", body: `{}`, cookie: admin})
	if json.Unmarshal(w.Body.Bytes(), &link) != nil || w.Code != http.StatusOK || link.Link != "" || !link.EmailSent {
		t.Fatalf("password link: %d %s", w.Code, w.Body)
	}
	a.svc.Wait()
	reset := a.mailer.Sent[len(a.mailer.Sent)-1].Body
	_, fragment, _ := strings.Cut(reset, "#token=")
	token, _ := url.QueryUnescape(strings.Fields(fragment)[0])
	w = a.do(req{method: "POST", path: "/api/auth/password/reset", body: `{"token":"` + token + `","password":"another password"}`})
	if w.Code != http.StatusOK || cookieOf(w, "_session") == nil {
		t.Fatalf("reset: %d %s", w.Code, w.Body)
	}
	ana = sessionOf(t, w).Value
	want(t, "change, wrong password", a.do(req{method: "PUT", path: "/api/me/password", body: `{"currentPassword":"nope","password":"` + pw + `"}`, cookie: ana}),
		http.StatusBadRequest, "wrong_password")
	if w := a.do(req{method: "PUT", path: "/api/me/password", body: `{"currentPassword":"another password","password":"` + pw + `"}`, cookie: ana}); w.Code != http.StatusNoContent {
		t.Fatalf("change: %d %s", w.Code, w.Body)
	}
	second := sessionOf(t, a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`})).Value
	var list []accounts.SessionView
	if w := a.do(req{method: "GET", path: "/api/me/sessions", cookie: second}); json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 2 {
		t.Fatalf("sessions: %s", w.Body)
	}
	for _, s := range list {
		if !s.Current {
			if w := a.do(req{method: "DELETE", path: "/api/me/sessions/" + s.ID, cookie: second}); w.Code != http.StatusNoContent {
				t.Fatalf("revoke: %d %s", w.Code, w.Body)
			}
		}
	}
	want(t, "the revoked one", a.do(req{method: "GET", path: "/api/me", cookie: ana}), http.StatusUnauthorized, "signed_out")
	third := sessionOf(t, a.do(req{method: "POST", path: "/api/auth/login", body: `{"email":"ana@b.c","password":"` + pw + `"}`})).Value
	if w := a.do(req{method: "DELETE", path: "/api/me/sessions", cookie: second}); w.Code != http.StatusNoContent {
		t.Fatalf("revoke the others: %d %s", w.Code, w.Body)
	}
	want(t, "another one", a.do(req{method: "GET", path: "/api/me", cookie: third}), http.StatusUnauthorized, "signed_out")
	want(t, "delete, wrong password", a.do(req{method: "DELETE", path: "/api/me", body: `{"password":"nope"}`, cookie: second}),
		http.StatusBadRequest, "wrong_password")
	w = a.do(req{method: "DELETE", path: "/api/me", body: `{"password":"` + pw + `"}`, cookie: second})
	if c := sessionOf(t, w); w.Code != http.StatusNoContent || c.MaxAge >= 0 {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	want(t, "the last admin", a.do(req{method: "DELETE", path: "/api/me", body: `{"password":"` + pw + `"}`, cookie: admin}),
		http.StatusConflict, "last_admin")
}

// invite makes an account through an invite and returns its session.
func invite(t *testing.T, a *app, admin, email string) string {
	t.Helper()
	inv, err := a.svc.CreateInvite(ctx, a.user(t, admin), email, false)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := a.svc.AcceptInvite(ctx, tokenOf(inv.Link), "Ana", strings.SplitN(email, "@", 2)[0], pw)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// An invite is accepted with a passkey instead of a password: the answer shows the recovery codes it brought.
func TestAcceptInviteWithPasskey(t *testing.T) {
	a := newApp(t, config{})
	admin := a.setUp(t)
	inv, err := a.svc.CreateInvite(ctx, a.user(t, admin), "ana@b.c", false)
	if err != nil {
		t.Fatal(err)
	}
	c := ceremony(t, a.do(req{method: "POST", path: "/api/auth/new-account/options", body: `{"label":"ana@b.c","name":"Ana"}`}))
	w := a.do(req{method: "POST", path: "/api/invites/accept", body: answer(c, "", map[string]any{"token": tokenOf(inv.Link), "name": "Ana",
		"username": "ana", "passkeyName": "Phone"})})
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"recoveryCodes":["`) || cookieOf(w, "_session") == nil {
		t.Fatalf("accept: %d %s", w.Code, w.Body)
	}
}

// A store down is the app's to log, never the person's to read.
func TestStateStorageDown(t *testing.T) {
	a := newApp(t, config{})
	a.repo.Fail["CountUsers"] = true
	want(t, "state", a.do(req{method: "GET", path: "/api/auth/state"}), http.StatusInternalServerError, "internal")
}

// Every sign-up made counts against its network, mail or none: ten an hour, then too_many_attempts; a refused one (a
// typo, a taken username without mail) uses no slot; another network still signs up.
func TestSignUpLimit(t *testing.T) {
	for name, mail := range map[string]bool{"with mail": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			a := newApp(t, config{mail: mail, opts: accounts.Options[user]{Registration: true}})
			a.setUp(t)
			signUp := func(email, username, remote string) *httptest.ResponseRecorder {
				return a.do(req{method: "POST", path: "/api/auth/register", remote: remote,
					body: fmt.Sprintf(`{"email":"%s","name":"A","username":"%s","password":"%s"}`, email, username, pw)})
			}
			made := 10
			if mail {
				made--
			}
			for i := range made {
				if w := signUp(fmt.Sprintf("a%d@b.c", i), fmt.Sprintf("user%d", i), ""); w.Code != http.StatusAccepted && w.Code != http.StatusCreated {
					t.Fatalf("sign-up %d: %d %s", i, w.Code, w.Body)
				}
				if i == 0 {
					if w := signUp("typo", "typo", ""); w.Code != http.StatusBadRequest {
						t.Fatalf("a typo: %d %s", w.Code, w.Body)
					}
					// With mail, a taken username is answered as any sign-up made (it goes at the link), and counts.
					if w := signUp("other@b.c", "user0", ""); !mail && w.Code != http.StatusConflict {
						t.Fatalf("a taken username: %d %s", w.Code, w.Body)
					}
				}
			}
			want(t, "11th", signUp("a10@b.c", "user10", ""), http.StatusTooManyRequests, "too_many_attempts")
			if w := signUp("a11@b.c", "user11", "198.51.100.7:1234"); w.Code != http.StatusAccepted && w.Code != http.StatusCreated {
				t.Errorf("another network: %d %s", w.Code, w.Body)
			}
		})
	}
}

// The sign-up email is in the page's language, else in the browser's.
func TestSignUpLanguage(t *testing.T) {
	a := newApp(t, config{mail: true, opts: accounts.Options[user]{Registration: true}})
	a.setUp(t)
	for i, c := range []struct{ page, browser, want string }{{`"fr"`, "en", "Confirmez"}, {`""`, "fr-FR,fr;q=0.9", "Confirmez"}, {`"en"`, "fr", "Confirm "}} {
		body := fmt.Sprintf(`{"email":"l%d@b.c","name":"A","username":"lang%d","password":"%s","language":%s}`, i, i, pw, c.page)
		if w := a.do(req{method: "POST", path: "/api/auth/register", body: body, header: map[string]string{"Accept-Language": c.browser}}); w.Code != http.StatusAccepted {
			t.Fatalf("sign-up: %d %s", w.Code, w.Body)
		}
		a.svc.Wait()
		if got := a.mailer.Sent[len(a.mailer.Sent)-1].Subject; !strings.HasPrefix(got, c.want) {
			t.Errorf("page %s, browser %q: %q", c.page, c.browser, got)
		}
	}
}
