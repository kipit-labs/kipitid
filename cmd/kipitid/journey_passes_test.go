package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	kipitid "github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/internal/config"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin lets an app call another. It then gets passes to act there as people signed in to it, which the other app
// verifies, and no more once the admin, a sign-out or a ban ends it. A pass is no ID or access token, nor either a pass.
func TestJourneyPasses(t *testing.T) {
	ctx := context.Background()
	spendApp := &fitApp{}
	var spend *kipitid.Client
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+kipitid.StartPath, func(w http.ResponseWriter, r *http.Request) { spend.Start(w, r) })
	mux.HandleFunc("GET "+kipitid.CallbackPath, func(w http.ResponseWriter, r *http.Request) { spend.Callback(w, r) })
	spendSrv := httptest.NewServer(mux)
	t.Cleanup(spendSrv.Close)
	app := newTestApp(t, func(cfg *config.Config) {
		cfg.Clients = []domain.OIDCClient{
			{ID: "together", Profile: "kipit", Secrets: []string{appSecret}, RedirectURIs: []string{"https://together.test" + kipitid.CallbackPath}},
			{ID: "spend", Name: "Money", Profile: "kipit", Secrets: []string{appSecret}, RedirectURIs: []string{spendSrv.URL + kipitid.CallbackPath}},
			{ID: "grafana", Profile: "oidc", Secrets: []string{appSecret}, RedirectURIs: []string{"https://grafana.test/cb"}}}
		cfg.SecretKey = secretKey
	})
	connect := func(id, url string) *kipitid.Client {
		return kipitid.New(kipitid.Config{Issuer: issuer, ClientID: id, ClientSecret: appSecret, AppURL: url,
			HTTPClient: &http.Client{Transport: app.transport()}}, spendApp)
	}
	together := connect("together", "https://together.test")
	spend = connect("spend", spendSrv.URL)
	admin := app.setUp(t)
	ana := app.join(t, admin, "ana@kipitid.test", "Ana")
	anaID, sid := ana.me().ID, ana.sessionID()

	let := func(app, access string) response {
		return admin.do("PUT", "/api/admin/clients/together/calls/"+app, map[string]string{"access": access}, nil)
	}
	// Each asks as an app just started would: a client keeps its good passes.
	refused := func(what, code string, r kipitid.PassRequest) {
		t.Helper()
		var e *kipitid.APIError
		if p, err := connect("together", "").Pass(ctx, r); !errors.As(err, &e) || e.Status != http.StatusForbidden || e.Code != code {
			t.Errorf("%s: %+v, %v, want %s", what, p, err, code)
		}
	}
	read := kipitid.PassRequest{Subject: anaID, SID: sid, App: "spend"}
	write := read
	write.Write = true

	refused("before the admin lets it", "call_refused", read)
	want(t, "a member lets it", ana.do("PUT", "/api/admin/clients/together/calls/spend", map[string]string{"access": "write"}, nil), http.StatusForbidden, "admin_only")
	want(t, "an app that isn't a kipit app", let("grafana", "read"), http.StatusBadRequest, "invalid_call")
	want(t, "an unknown app", let("nope", "read"), http.StatusNotFound, "not_found")
	want(t, "to read", let("spend", "read"), http.StatusNoContent)
	if apps, err := together.CallableApps(ctx); err != nil || len(apps) != 1 || apps[0] != (kipitid.CallableApp{ID: "spend", Name: "Money", URL: spendSrv.URL}) {
		t.Errorf("callable apps %+v, %v", apps, err)
	}
	pass, err := together.Pass(ctx, read)
	if err != nil || pass.URL != spendSrv.URL || time.Until(pass.ExpiresAt) > 5*time.Minute {
		t.Fatalf("pass %+v, %v", pass, err)
	}
	if got, err := spend.VerifyPass(ctx, pass.Token); err != nil || got != (kipitid.PassClaims{Subject: anaID, Caller: "together"}) {
		t.Errorf("verified %+v, %v", got, err)
	}
	if got, err := together.VerifyPass(ctx, pass.Token); !errors.Is(err, kipitid.ErrRefused) {
		t.Errorf("another app takes spend's pass: %+v, %v", got, err)
	}
	refused("to write", "call_refused", write)
	want(t, "to write too", let("spend", "write"), http.StatusNoContent)
	if p, err := together.Pass(ctx, write); err != nil {
		t.Error(err)
	} else if got, err := spend.VerifyPass(ctx, p.Token); err != nil || !got.Write {
		t.Errorf("a pass to write: %+v, %v", got, err)
	}
	full := kipitid.PassRequest{Subject: anaID, SID: sid, App: "spend", Full: true}
	refused("all she could do", "call_refused", full)
	if got, err := spend.VerifyFullPass(ctx, pass.Token); !errors.Is(err, kipitid.ErrRefused) {
		t.Errorf("a pass to read taken for a full one: %+v, %v", got, err)
	}
	want(t, "all she could do, let", let("spend", "full"), http.StatusNoContent)
	if p, err := together.Pass(ctx, full); err != nil {
		t.Error(err)
	} else if got, err := spend.VerifyFullPass(ctx, p.Token); err != nil || got.Subject != anaID || got.Email != "ana@kipitid.test" ||
		got.Name != "Ana" || got.SID != sid || time.Since(got.AuthTime) > time.Minute || got.Admin {
		t.Errorf("a full pass: %+v, %v", got, err)
	} else if got, err := together.VerifyFullPass(ctx, p.Token); !errors.Is(err, kipitid.ErrRefused) {
		t.Errorf("another app takes spend's full pass: %+v, %v", got, err)
	}
	want(t, "back to writing", let("spend", "write"), http.StatusNoContent)
	refused("a full one no longer", "call_refused", full)
	refused("someone who isn't the session's", "session_over", kipitid.PassRequest{Subject: admin.me().ID, SID: sid, App: "spend"})

	// kipitid signs passes and ID tokens with one key: neither passes for the other.
	browser := app.browserOf(t)
	browser.signIn("ana@kipitid.test")
	browser.follow(spendSrv.URL + kipitid.StartPath)
	idToken := spendApp.last(t).IDToken
	if got, err := spend.VerifyPass(ctx, idToken); !errors.Is(err, kipitid.ErrRefused) {
		t.Errorf("spend's own ID token as a pass: %+v, %v", got, err)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, app.url+"/oidc/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+pass.Token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusUnauthorized {
		t.Errorf("userinfo takes a pass: %d", res.StatusCode)
	}
	browser.follow(issuer + "/oidc/end_session?id_token_hint=" + pass.Token)
	if browser.me().ID != anaID {
		t.Error("a pass signed Ana out")
	}

	want(t, "sign out", ana.do("POST", "/api/auth/logout", nil, nil), http.StatusNoContent)
	refused("signed out", "session_over", read)
	read.SID = browser.sessionID()
	if _, err := together.Pass(ctx, read); err != nil {
		t.Errorf("her other session: %v", err)
	}
	want(t, "ban", admin.do("PUT", "/api/admin/users/"+anaID+"/ban", map[string]string{"reason": "x"}, nil), http.StatusNoContent)
	refused("banned", "session_over", read)
	want(t, "no longer", let("spend", "none"), http.StatusNoContent)
	refused("once the admin took it back", "call_refused", read)
	if !has(audit(t, admin), "client_updated", "") {
		t.Error("no client_updated event")
	}
}
