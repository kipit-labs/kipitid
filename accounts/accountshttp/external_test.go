package accountshttp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

const idp = "https://idp.test"

// withProvider is an app whose admin (session admin) has a second factor, and an outside provider making accounts
// for any verified email.
func withProvider(t *testing.T, c config) (a *app, admin string, p accounts.Provider) {
	t.Helper()
	a = newApp(t, c)
	admin = a.setUp(t)
	a.enroll(t, admin)
	p = a.repo.AddProvider(accounts.Provider{Name: "IdP", Issuer: idp, ClientID: "app", ClientSecret: []byte("sealed:s"),
		Policy: accounts.ProviderCreate})
	return a, admin, p
}

// start starts a sign-in at a provider and returns the flow's cookie and where the provider sends the browser back.
func (a *app) start(t *testing.T, path, body, session string) (*http.Cookie, string) {
	t.Helper()
	w := a.do(req{method: "POST", path: path, body: body, cookie: session})
	var st struct{ URL string }
	flow := cookieOf(w, "_external")
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || flow == nil {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	to, _ := url.Parse(st.URL)
	return flow, accountshttp.CallbackPath + "?code=c&state=" + url.QueryEscape(to.Query().Get("state"))
}

// callback comes back from the provider with the browser's flow cookie (none for nil).
func (a *app) callback(back string, flow *http.Cookie, session string) *httptest.ResponseRecorder {
	h := map[string]string{}
	if flow != nil {
		h = with(flow)
	}
	return a.do(req{method: "GET", path: back, header: h, cookie: session})
}

func TestExternalCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		a, _, p := withProvider(t, config{secure: secure})
		flow, _ := a.start(t, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
		// __Host- over HTTPS: a sibling subdomain can't plant a state of its own.
		if !flow.HttpOnly || flow.SameSite != http.SameSiteLaxMode || flow.Secure != secure || flow.Path != "/" || flow.MaxAge != 600 ||
			strings.HasPrefix(flow.Name, "__Host-") != secure {
			t.Errorf("secure %v: %+v", secure, flow)
		}
	}
}

// A first sign-in through a creating provider: the account is made, signed in, and lands on the page it started from.
func TestExternalSignInRoutes(t *testing.T) {
	a, _, p := withProvider(t, config{})
	want(t, "unknown provider", a.do(req{method: "POST", path: "/api/auth/external/nope/start", body: `{}`}), http.StatusNotFound, "not_found")

	a.fed.Identity = accounts.Identity{Subject: "zoe", Email: "zoe@b.c", EmailVerified: true, Name: "Zoé"}
	_, back := a.start(t, "/api/auth/external/"+p.ID+"/start", `{"page":"/?authRequest=r1"}`, "")
	w := a.callback(back, nil, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?authRequest=r1&external_error=external_expired" ||
		cookieOf(w, "_session") != nil {
		t.Fatalf("without the cookie: %d %v", w.Code, w.Header())
	}
	flow, back := a.start(t, "/api/auth/external/"+p.ID+"/start", `{"page":"/?authRequest=r1"}`, "")
	w = a.callback(back, flow, "")
	if c := cookieOf(w, "_external"); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?authRequest=r1" || c == nil || c.MaxAge >= 0 {
		t.Fatalf("signed in: %d %v", w.Code, w.Header())
	}
	zoe := sessionOf(t, w).Value
	if cookieOf(w, "_device") == nil {
		t.Error("no device cookie")
	}

	w = a.do(req{method: "GET", path: "/api/me/identities", cookie: zoe})
	var ids struct {
		Password   bool
		Identities []struct{ ID, Provider string }
	}
	if json.Unmarshal(w.Body.Bytes(), &ids) != nil || ids.Password || len(ids.Identities) != 1 || ids.Identities[0].Provider != "IdP" {
		t.Fatalf("identities: %s", w.Body)
	}
	// No password: the session alone changes nothing, until Zoé confirms it's her at the provider.
	want(t, "unlink unconfirmed", a.do(req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":""}`, cookie: zoe}),
		http.StatusForbidden, "confirm_required")
	a.fed.Identity.AuthTime = a.clock.Now() // a fresh sign-in there
	flow, back = a.start(t, "/api/me/confirm", `{"provider":"`+p.ID+`"}`, zoe)
	if w := a.callback(back, flow, zoe); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("confirmed: %d %v", w.Code, w.Header())
	}
	want(t, "the last way in", a.do(req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":""}`, cookie: zoe}),
		http.StatusConflict, "last_sign_in")
}

// Linking needs the password, counted as sign-ins are; the identity then signs in to the account.
func TestLinkRoutes(t *testing.T) {
	a, admin, p := withProvider(t, config{})
	want(t, "wrong password", a.do(req{method: "POST", path: "/api/me/identities", body: `{"provider":"` + p.ID + `","password":"wrong"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	a.fed.Identity = accounts.Identity{Subject: "admin-sub"}
	flow, back := a.start(t, "/api/me/identities", `{"provider":"`+p.ID+`","password":"`+pw+`"}`, admin)
	w := a.callback(back, flow, admin)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, "_session") != nil {
		t.Fatalf("linked: %d %v", w.Code, w.Header())
	}
	// The admin has a second factor: the provider's sign-in waits for it.
	flow, back = a.start(t, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
	w = a.callback(back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, "_session") != nil || cookieOf(w, "_mfa") == nil {
		t.Fatalf("second step: %d %v", w.Code, w.Header())
	}

	var ids struct{ Identities []struct{ ID string } }
	_ = json.Unmarshal(a.do(req{method: "GET", path: "/api/me/identities", cookie: admin}).Body.Bytes(), &ids)
	want(t, "unlink, wrong password", a.do(req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":"x"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	if w := a.do(req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":"` + pw + `"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("unlink: %d %s", w.Code, w.Body)
	}
}

// An invite accepted through a provider goes back to the invite, its token in the fragment, when it fails.
func TestExternalInviteRoutes(t *testing.T) {
	a, admin, p := withProvider(t, config{})
	a.fed.Identity = accounts.Identity{Subject: "s"}
	flow, back := a.start(t, "/api/auth/external/"+p.ID+"/invite", `{"token":"bogus","name":"Zoé","username":"zoe"}`, "")
	w := a.callback(back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/invite?external_error=invalid_invite#token=bogus" {
		t.Fatalf("bad invite: %d %v", w.Code, w.Header())
	}
	var inv struct{ Link string }
	_ = json.Unmarshal(a.do(req{method: "POST", path: "/api/admin/invites", body: `{"email":"zoe@b.c"}`, cookie: admin}).Body.Bytes(), &inv)
	flow, back = a.start(t, "/api/auth/external/"+p.ID+"/invite", `{"token":"`+tokenOf(inv.Link)+`","name":"Zoé","username":"zoe"}`, "")
	w = a.callback(back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, "_session") == nil {
		t.Fatalf("accepted: %d %v", w.Code, w.Header())
	}
}

// A failure that isn't the person's to act on goes back as internal, and is logged.
func TestExternalCallbackInternal(t *testing.T) {
	a, _, p := withProvider(t, config{})
	a.fed.Identity = accounts.Identity{Subject: "s", Email: "s@b.c", EmailVerified: true}
	a.repo.Fail["CreateExternalUser"] = true
	flow, back := a.start(t, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
	if w := a.callback(back, flow, ""); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?external_error=internal" {
		t.Fatalf("storage down: %d %v", w.Code, w.Header())
	}
}

// Every start keeps a flow in memory: they count against the network, with the passkey ceremonies.
func TestExternalStartsLimited(t *testing.T) {
	a, _, p := withProvider(t, config{})
	var w *httptest.ResponseRecorder
	for range 31 {
		w = a.do(req{method: "POST", path: "/api/auth/external/" + p.ID + "/start", body: `{}`})
	}
	want(t, "31st", w, http.StatusTooManyRequests, "too_many_attempts")
	want(t, "invites too", a.do(req{method: "POST", path: "/api/auth/external/" + p.ID + "/invite", body: `{}`}), http.StatusTooManyRequests, "too_many_attempts")
}

// The callback takes anyone's state: made-up ones count as failures against the network, as wrong passwords do.
func TestExternalCallbackLimited(t *testing.T) {
	a := newApp(t, config{})
	var w *httptest.ResponseRecorder
	for range 11 {
		w = a.do(req{method: "GET", path: accountshttp.CallbackPath + "?state=made-up&code=x"})
	}
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?external_error=too_many_attempts" {
		t.Fatalf("11th: %d %v", w.Code, w.Header())
	}
}

// A provider whose sign-in is off refuses to start.
func TestProviderSignInOff(t *testing.T) {
	a, _, p := withProvider(t, config{})
	p.SignInOff = true
	a.repo.PutProvider(p)
	want(t, "start", a.do(req{method: "POST", path: "/api/auth/external/" + p.ID + "/start", body: `{"page":"/"}`}),
		http.StatusForbidden, "provider_sign_in_off")
}
