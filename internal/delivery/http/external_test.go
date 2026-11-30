package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// withProvider is an API whose admin (session admin) added idp, a provider making accounts for any verified email.
func withProvider(t *testing.T, cfg config.Config) (a *API, admin string, idp *clienttest.Provider, p domain.ExternalProvider) {
	t.Helper()
	a = newAPI(t, cfg, nil)
	admin = setUp(t, a)
	enroll(t, a, admin)
	idp = clienttest.New(t, "kipitid", "idp-secret-0123456789")
	w := do(a, req{method: "POST", path: "/api/admin/providers", cookie: admin,
		body: `{"name":"IdP","issuer":"` + idp.URL + `","clientId":"kipitid","clientSecret":"idp-secret-0123456789","policy":"create"}`})
	if w.Code != http.StatusCreated || strings.Contains(w.Body.String(), "secret") || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatalf("add provider: %d %s", w.Code, w.Body)
	}
	return a, admin, idp, p
}

// start starts a sign-in at p and returns the flow's cookie and where the provider sends the browser back.
func start(t *testing.T, a *API, path, body, session string) (*http.Cookie, *url.URL) {
	t.Helper()
	w := do(a, req{method: "POST", path: path, body: body, cookie: session})
	var st struct{ URL string }
	flow := cookieOf(w, externalCookie)
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &st) != nil || flow == nil {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(st.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	back, err := url.Parse(res.Header.Get("Location"))
	if err != nil || back.Path != "/api/auth/external/callback" {
		t.Fatalf("provider: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	return flow, back
}

// callback comes back from the provider with the browser's flow cookie (none for nil).
func callback(a *API, back *url.URL, flow *http.Cookie, session string) *httptest.ResponseRecorder {
	h := map[string]string{}
	if flow != nil {
		h["Cookie"] = flow.Name + "=" + flow.Value
	}
	return do(a, req{method: "GET", path: back.RequestURI(), header: h, cookie: session})
}

func TestExternalCookie(t *testing.T) {
	for _, secure := range []bool{false, true} {
		a, _, idp, p := withProvider(t, config.Config{CookieSecure: secure})
		idp.SignIn(&clienttest.User{Subject: "z"})
		flow, _ := start(t, a, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
		// __Host- over HTTPS: a sibling subdomain can't plant a state of its own.
		if !flow.HttpOnly || flow.SameSite != http.SameSiteLaxMode || flow.Secure != secure || flow.Path != "/" || flow.MaxAge != 600 ||
			strings.HasPrefix(flow.Name, "__Host-") != secure {
			t.Errorf("secure %v: %+v", secure, flow)
		}
	}
}

// A first sign-in through a creating provider: the account is made, signed in, and lands on the page it started from.
func TestExternalSignInRoutes(t *testing.T) {
	a, admin, idp, p := withProvider(t, config.Config{})
	w := do(a, req{method: "GET", path: "/api/auth/state"})
	if !strings.Contains(w.Body.String(), `"providers":[{"id":"`+p.ID+`","name":"IdP"}]`) {
		t.Errorf("state: %s", w.Body)
	}
	want(t, "unknown provider", do(a, req{method: "POST", path: "/api/auth/external/nope/start", body: `{}`}), http.StatusNotFound, "not_found")

	idp.SignIn(&clienttest.User{Subject: "zoe", Email: "zoe@b.c", EmailVerified: true, Name: "Zoé"})
	_, back := start(t, a, "/api/auth/external/"+p.ID+"/start", `{"page":"/?authRequest=r1"}`, "")
	w = callback(a, back, nil, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?authRequest=r1&external_error=external_expired" ||
		cookieOf(w, sessionCookie) != nil {
		t.Fatalf("without the cookie: %d %v", w.Code, w.Header())
	}
	flow, back := start(t, a, "/api/auth/external/"+p.ID+"/start", `{"page":"/?authRequest=r1"}`, "")
	w = callback(a, back, flow, "")
	if c := cookieOf(w, externalCookie); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/oidc/login?id=r1" || c == nil || c.MaxAge >= 0 {
		t.Fatalf("signed in: %d %v", w.Code, w.Header())
	}
	zoe := sessionOf(t, w).Value
	if cookieOf(w, deviceCookie) == nil {
		t.Error("no device cookie")
	}

	w = do(a, req{method: "GET", path: "/api/me/identities", cookie: zoe})
	var ids struct {
		Password   bool
		Identities []struct{ ID, Provider string }
	}
	if json.Unmarshal(w.Body.Bytes(), &ids) != nil || ids.Password || len(ids.Identities) != 1 || ids.Identities[0].Provider != "IdP" {
		t.Fatalf("identities: %s", w.Body)
	}
	// No password: the session alone changes nothing, until Zoé confirms it's her at the provider.
	want(t, "unlink unconfirmed", do(a, req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":""}`, cookie: zoe}),
		http.StatusForbidden, "confirm_required")
	flow, back = start(t, a, "/api/me/confirm", `{"provider":"`+p.ID+`"}`, zoe)
	if w := callback(a, back, flow, zoe); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("confirmed: %d %v", w.Code, w.Header())
	}
	want(t, "the last way in", do(a, req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":""}`, cookie: zoe}),
		http.StatusConflict, "last_sign_in")
	want(t, "the provider of an account", do(a, req{method: "DELETE", path: "/api/admin/providers/" + p.ID, cookie: admin}),
		http.StatusConflict, "provider_in_use")
	w = do(a, req{method: "GET", path: "/api/admin/providers", cookie: admin})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"policy":"create"`) || strings.Contains(w.Body.String(), "Secret") {
		t.Errorf("providers: %s", w.Body)
	}
}

// Linking needs the password, counted as sign-ins are; the identity then signs in to the account.
func TestLinkRoutes(t *testing.T) {
	a, admin, idp, p := withProvider(t, config.Config{})
	want(t, "wrong password", do(a, req{method: "POST", path: "/api/me/identities", body: `{"provider":"` + p.ID + `","password":"wrong"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	idp.SignIn(&clienttest.User{Subject: "admin-sub"})
	flow, back := start(t, a, "/api/me/identities", `{"provider":"`+p.ID+`","password":"`+pw+`"}`, admin)
	w := callback(a, back, flow, admin)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, sessionCookie) != nil {
		t.Fatalf("linked: %d %v", w.Code, w.Header())
	}
	// The admin has a second factor: the provider's sign-in waits for it.
	flow, back = start(t, a, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
	w = callback(a, back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, sessionCookie) != nil || cookieOf(w, mfaCookie) == nil {
		t.Fatalf("second step: %d %v", w.Code, w.Header())
	}

	var ids struct{ Identities []struct{ ID string } }
	_ = json.Unmarshal(do(a, req{method: "GET", path: "/api/me/identities", cookie: admin}).Body.Bytes(), &ids)
	want(t, "unlink, wrong password", do(a, req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":"x"}`, cookie: admin}),
		http.StatusBadRequest, "wrong_password")
	if w := do(a, req{method: "DELETE", path: "/api/me/identities/" + ids.Identities[0].ID, body: `{"password":"` + pw + `"}`, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("unlink: %d %s", w.Code, w.Body)
	}
	if w := do(a, req{method: "DELETE", path: "/api/admin/providers/" + p.ID, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
}

// An invite accepted through a provider goes back to the invite, its token in the fragment, when it fails.
func TestExternalInviteRoutes(t *testing.T) {
	a, admin, idp, p := withProvider(t, config.Config{})
	idp.SignIn(&clienttest.User{Subject: "s"})
	flow, back := start(t, a, "/api/auth/external/"+p.ID+"/invite", `{"token":"bogus","name":"Zoé","username":"zoe"}`, "")
	w := callback(a, back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/invite?external_error=invalid_invite#token=bogus" {
		t.Fatalf("bad invite: %d %v", w.Code, w.Header())
	}
	var inv struct{ Link string }
	_ = json.Unmarshal(do(a, req{method: "POST", path: "/api/admin/invites", body: `{"email":"zoe@b.c"}`, cookie: admin}).Body.Bytes(), &inv)
	token, _ := url.ParseQuery(strings.SplitN(inv.Link, "#", 2)[1])
	flow, back = start(t, a, "/api/auth/external/"+p.ID+"/invite", `{"token":"`+token.Get("token")+`","name":"Zoé","username":"zoe"}`, "")
	w = callback(a, back, flow, "")
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" || cookieOf(w, sessionCookie) == nil {
		t.Fatalf("accepted: %d %v", w.Code, w.Header())
	}
}

// Every start keeps a flow in memory: they count against the network, with the passkey ceremonies.
func TestExternalStartsLimited(t *testing.T) {
	a, _, _, p := withProvider(t, config.Config{})
	var w *httptest.ResponseRecorder
	for range 31 {
		w = do(a, req{method: "POST", path: "/api/auth/external/" + p.ID + "/start", body: `{}`})
	}
	want(t, "31st", w, http.StatusTooManyRequests, "too_many_attempts")
	want(t, "invites too", do(a, req{method: "POST", path: "/api/auth/external/" + p.ID + "/invite", body: `{}`}), http.StatusTooManyRequests, "too_many_attempts")
}

// The callback takes anyone's state: made-up ones count as failures against the network, as wrong passwords do.
func TestExternalCallbackLimited(t *testing.T) {
	a := newAPI(t, config.Config{}, nil)
	var w *httptest.ResponseRecorder
	for range 11 {
		w = do(a, req{method: "GET", path: "/api/auth/external/callback?state=made-up&code=x"})
	}
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?external_error=too_many_attempts" {
		t.Fatalf("11th: %d %v", w.Code, w.Header())
	}
}

// An admin turns sign-in through a provider off, and back on.
func TestProviderSignInOffRoutes(t *testing.T) {
	a, admin, _, p := withProvider(t, config.Config{})
	off := "/api/admin/providers/" + p.ID + "/sign-in-off"
	if w := do(a, req{method: "PUT", path: off, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("off: %d %s", w.Code, w.Body)
	}
	want(t, "start", do(a, req{method: "POST", path: "/api/auth/external/" + p.ID + "/start", body: `{"page":"/"}`}),
		http.StatusForbidden, "provider_sign_in_off")
	if w := do(a, req{method: "GET", path: "/api/auth/state"}); strings.Contains(w.Body.String(), p.ID) {
		t.Errorf("state: %s", w.Body)
	}
	if w := do(a, req{method: "GET", path: "/api/admin/providers", cookie: admin}); !strings.Contains(w.Body.String(), `"signInOff":true`) {
		t.Errorf("providers: %s", w.Body)
	}
	if w := do(a, req{method: "DELETE", path: off, cookie: admin}); w.Code != http.StatusNoContent {
		t.Fatalf("on: %d %s", w.Code, w.Body)
	}
	start(t, a, "/api/auth/external/"+p.ID+"/start", `{"page":"/"}`, "")
	want(t, "unknown", do(a, req{method: "PUT", path: "/api/admin/providers/nope/sign-in-off", cookie: admin}), http.StatusNotFound, "not_found")
}
