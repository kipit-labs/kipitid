package main

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/zitadel/oidc/v3/pkg/client/rp"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/internal/usecase/provider"
)

const idpSecret = "idp-secret-0123456789abcdef"

// addProvider has admin add idp, with policy, and returns its id.
func addProvider(t *testing.T, admin *client, idp *clienttest.Provider, name, policy string, domains ...string) string {
	t.Helper()
	var p struct{ ID string }
	want(t, "add "+name, admin.do("POST", "/api/admin/providers", map[string]any{"name": name, "issuer": idp.URL,
		"clientId": idp.ClientID, "clientSecret": idpSecret, "policy": policy, "domains": domains}, &p), http.StatusCreated)
	return p.ID
}

// viaProvider starts a sign-in at a provider with POST path, goes through the provider (which answers at once for
// whoever is signed in there) and returns where kipitid sent the browser last.
func (c *client) viaProvider(path string, body any) *url.URL {
	c.t.Helper()
	var st struct{ URL string }
	want(c.t, "start "+path, c.do("POST", path, body, &st), http.StatusOK)
	res, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Get(st.URL)
	if err != nil {
		c.t.Fatal(err)
	}
	_ = res.Body.Close()
	back, err := res.Location()
	if err != nil || back.Host != "kipitid.test" {
		c.t.Fatalf("provider answered %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	return c.follow(back.String())
}

// Zoé gets an account from her first sign-in at a creating provider, through an app, which learns she signed in
// there (amr ext). Ana links the provider from her account with her password, then signs in with it. An admin signing
// in with it still passes kipitid's second factor before any admin right. An app's prompt=login has the provider ask
// again. No one loses their last way to sign in.
func TestJourneyExternalProvider(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	app.join(t, admin, "ana@kipitid.test", "Ana")
	party := app.app(t, appSecret)
	idp := clienttest.New(t, "kipitid", idpSecret)
	id := addProvider(t, admin, idp, "Home", "create")
	start := "/api/auth/external/" + id + "/start"

	// Zoé, signed out, comes from the app and picks the provider on the sign-in page.
	zoe := app.browser(t)
	idp.SignIn(&clienttest.User{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, Name: "Zoé"})
	f := newFlow("zoe")
	page := authorize(t, zoe, party, f)
	tokens, e := exchange(t, party, code(t, zoe.viaProvider(start, map[string]string{"page": page.RequestURI()}), f), f)
	if e != "" {
		t.Fatal(e)
	}
	if idt := tokens.IDTokenClaims; idt.Email != "zoe@home.test" || !bool(idt.EmailVerified) || idt.Name != "Zoé" ||
		!slices.Equal(idt.AuthenticationMethodsReferences, []string{"ext"}) || idt.AuthenticationContextClassReference != provider.ACRExternal {
		t.Errorf("ID token = %+v", idt)
	}

	// prompt=login: kipitid sends her back to the provider, which asks again.
	f = newFlow("again")
	page = authorize(t, zoe, party, f, rp.AuthURLOpt(rp.WithPromptURLParam("login")))
	if page.Query().Get("login") != "1" {
		t.Fatalf("prompt=login: sent to %s", page)
	}
	if _, e = exchange(t, party, code(t, zoe.viaProvider(start, map[string]string{"page": page.RequestURI()}), f), f); e != "" {
		t.Fatal(e)
	}

	// She has no password: her session alone changes nothing about how she signs in, until she confirms it's her
	// by signing in again at the provider. Her only way in stays.
	var ids struct {
		Password   bool
		Identities []struct{ ID, Provider string }
	}
	want(t, "Zoé's identities", zoe.do("GET", "/api/me/identities", nil, &ids), http.StatusOK)
	if ids.Password || len(ids.Identities) != 1 || ids.Identities[0].Provider != "Home" {
		t.Fatalf("identities %+v", ids)
	}
	unlink := func() response {
		return zoe.do("DELETE", "/api/me/identities/"+ids.Identities[0].ID, map[string]string{"password": ""}, nil)
	}
	want(t, "unlink unconfirmed", unlink(), http.StatusForbidden, "confirm_required")
	want(t, "an authenticator app unconfirmed", zoe.do("POST", "/api/me/totp", map[string]string{"password": ""}, nil),
		http.StatusForbidden, "confirm_required")
	if at := zoe.viaProvider("/api/me/confirm", map[string]string{"provider": id}); at.Path != "/account" || at.RawQuery != "" {
		t.Fatalf("confirmed, back to %s", at)
	}
	want(t, "unlink the last way in", unlink(), http.StatusConflict, "last_sign_in")
	want(t, "an authenticator app", zoe.do("POST", "/api/me/totp", map[string]string{"password": ""}, nil), http.StatusOK)
	want(t, "remove Zoé's provider", admin.do("DELETE", "/api/admin/providers/"+id, nil, nil), http.StatusConflict, "provider_in_use")

	// Ana links it from her account, then signs in with it.
	anaBrowser := app.browser(t)
	anaBrowser.signIn("ana@kipitid.test")
	idp.SignIn(&clienttest.User{Subject: "ana-sub", Email: "ana@elsewhere.test"})
	want(t, "link with a wrong password", anaBrowser.do("POST", "/api/me/identities", map[string]string{"provider": id, "password": "wrong"}, nil),
		http.StatusBadRequest, "wrong_password")
	if at := anaBrowser.viaProvider("/api/me/identities", map[string]string{"provider": id, "password": password}); at.Path != "/account" || at.RawQuery != "" {
		t.Fatalf("linked, back to %s", at)
	}
	b := app.browser(t)
	b.viaProvider(start, map[string]string{"page": "/"})
	if me := b.me(); me.Email != "ana@kipitid.test" {
		t.Fatalf("signed in as %+v", me)
	}

	// The admin links it too; signing in with it waits for the second factor, and admin rights with it.
	idp.SignIn(&clienttest.User{Subject: "admin-sub"})
	adminBrowser := app.browser(t)
	adminBrowser.signIn("admin@kipitid.test")
	adminBrowser.viaProvider("/api/me/identities", map[string]string{"provider": id, "password": password})
	b = app.browser(t)
	if at := b.viaProvider(start, map[string]string{"page": "/admin"}); at.Path != "/admin" {
		t.Fatalf("second step on %s", at)
	}
	want(t, "admin before the second step", b.do("GET", "/api/admin/users", nil, nil), http.StatusUnauthorized, "signed_out")
	codes := app.recovery["admin@kipitid.test"]
	app.recovery["admin@kipitid.test"] = codes[1:]
	want(t, "second step", b.do("POST", "/api/auth/mfa", map[string]string{"code": codes[0]}, nil), http.StatusOK)
	want(t, "admin after it", b.do("GET", "/api/admin/users", nil, nil), http.StatusOK)
	f = newFlow("admin")
	tokens, e = exchange(t, party, code(t, authorize(t, b, party, f), f), f)
	if e != "" {
		t.Fatal(e)
	}
	if idt := tokens.IDTokenClaims; !slices.Equal(idt.AuthenticationMethodsReferences, []string{"ext", "otp", "mfa"}) ||
		idt.AuthenticationContextClassReference != provider.ACRMFA {
		t.Errorf("admin ID token amr %v acr %q", idt.AuthenticationMethodsReferences, idt.AuthenticationContextClassReference)
	}

	// Someone new whose email the provider didn't verify gets no account, and the refusal is audited.
	idp.SignIn(&clienttest.User{Subject: "yan-sub", Email: "yan@home.test"})
	if at := app.browser(t).viaProvider(start, map[string]string{"page": "/"}); at.Query().Get("external_error") != "external_unverified" {
		t.Errorf("unverified: sent to %s", at)
	}
	var events []domain.AuditEvent
	admin.do("GET", "/api/admin/audit", nil, &events)
	seen := map[domain.AuditKind]string{}
	for _, ev := range events {
		if _, ok := seen[ev.Kind]; !ok {
			seen[ev.Kind] = ev.Email + ev.Actor + " " + ev.Detail
		}
	}
	for kind, want := range map[domain.AuditKind]string{
		domain.AuditProviderAdded:   "admin@kipitid.test Home",
		domain.AuditRegistered:      "zoe@home.test Home",
		domain.AuditExternalLinked:  "admin@kipitid.test Home",
		domain.AuditExternalRefused: "yan@home.test Home: external_unverified",
	} {
		if seen[kind] != want {
			t.Errorf("audit %s = %q, want %q", kind, seen[kind], want)
		}
	}

	// Ana unlinks it with her password: it signs no one in any more.
	want(t, "Ana's identities", anaBrowser.do("GET", "/api/me/identities", nil, &ids), http.StatusOK)
	want(t, "unlink", anaBrowser.do("DELETE", "/api/me/identities/"+ids.Identities[0].ID, map[string]string{"password": password}, nil),
		http.StatusNoContent)
	idp.SignIn(&clienttest.User{Subject: "ana-sub"})
	if at := app.browser(t).viaProvider(start, map[string]string{"page": "/"}); at.Query().Get("external_error") != "external_unverified" {
		t.Errorf("after unlinking: sent to %s", at)
	}
}

// Whether a provider must ask again is kipitid's to say, from the app's request: a browser claiming otherwise, or a
// provider that doesn't say when it asked, doesn't get an app a sign-in older than it wants.
func TestJourneyExternalFreshness(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	party := app.app(t, appSecret)
	idp := clienttest.New(t, "kipitid", idpSecret)
	start := "/api/auth/external/" + addProvider(t, admin, idp, "Home", "create") + "/start"
	idp.SignIn(&clienttest.User{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, Name: "Zoé",
		AuthTime: time.Now().Add(-time.Hour)})
	// The provider says nothing of when its user gave their credentials.
	idp.Tamper(func(claims map[string]any) { delete(claims, "auth_time") })

	// Signed in to kipitid from its own page, then to an app wanting a sign-in of the last minute.
	zoe := app.browser(t)
	if at := zoe.viaProvider(start, map[string]string{"page": "/"}); at.Path != "/" || at.Query().Get("external_error") != "" {
		t.Fatalf("signed in to %s", at)
	}
	f := newFlow("recent")
	page := authorize(t, zoe, party, f, rp.AuthURLOpt(rp.WithURLParam("max_age", "60")))
	if page.Host != "kipitid.test" || page.Query().Get("login") != "1" {
		t.Fatalf("a sign-in of unknown age passed max_age: sent to %s", page)
	}

	// The browser has no say in it; kipitid asks the provider again, which can't prove it did.
	want(t, "the browser saying no", zoe.do("POST", start, map[string]any{"page": page.RequestURI(), "fresh": false}, nil),
		http.StatusBadRequest, "invalid_body")
	if at := zoe.viaProvider(start, map[string]string{"page": page.RequestURI()}); at.Path == "/callback" ||
		at.Query().Get("external_error") != "external_not_fresh" {
		t.Fatalf("sent to %s", at)
	}

	// A provider saying it asked just now passes.
	idp.Tamper(nil)
	if _, e := exchange(t, party, code(t, zoe.viaProvider(start, map[string]any{"page": page.RequestURI()}), f), f); e != "" {
		t.Fatal(e)
	}
}

// The apps learn of the people a provider brings as of any other: an account a provider makes is a user.upserted,
// one it refuses writes nothing, and deleting it (once confirmed at the provider) is a user.deleted and a tombstone.
func TestJourneyExternalPeopleSync(t *testing.T) {
	app := newTestApp(t, withClients)
	admin := app.setUp(t)
	trek := app.trek(t)
	idp := clienttest.New(t, "kipitid", idpSecret)
	id := addProvider(t, admin, idp, "Home", "create", "home.test")
	start := "/api/auth/external/" + id + "/start"
	var snap kipitid.Snapshot
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)

	idp.SignIn(&clienttest.User{Subject: "eve-sub", Email: "eve@elsewhere.test", EmailVerified: true})
	if at := app.browser(t).viaProvider(start, map[string]string{"page": "/"}); at.Query().Get("external_error") != "external_domain" {
		t.Fatalf("another domain: back to %s", at)
	}
	zoe := app.browser(t)
	idp.SignIn(&clienttest.User{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, Name: "Zoé"})
	zoe.viaProvider(start, map[string]string{"page": "/"})
	zoeID := zoe.me().ID
	es, cursor, _ := changes(t, trek, snap.Cursor)
	if kinds(es) != "user.upserted" || es[0].Subject != zoeID || es[0].User == nil || es[0].User.Name != "Zoé" {
		t.Fatalf("after the sign-ins: %+v", es)
	}

	want(t, "delete unconfirmed", zoe.do("DELETE", "/api/me", map[string]string{"password": ""}, nil), http.StatusForbidden, "confirm_required")
	zoe.viaProvider("/api/me/confirm", map[string]string{"provider": id})
	want(t, "delete", zoe.do("DELETE", "/api/me", map[string]string{"password": ""}, nil), http.StatusNoContent)
	if es, _, _ = changes(t, trek, cursor); kinds(es) != "user.deleted" || es[0].Subject != zoeID {
		t.Fatalf("after the deletion: %+v", es)
	}
	want(t, "snapshot", trek.do("GET", "/api/v1/snapshot", nil, &snap), http.StatusOK)
	if !slices.Contains(snap.Deleted, zoeID) || slices.ContainsFunc(snap.Users, func(u kipitid.User) bool { return u.Subject == zoeID }) {
		t.Errorf("snapshot = %+v", snap)
	}
}
