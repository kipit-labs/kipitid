package provider

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// passService has two kipit apps, trek (KIPITID_CLIENTS) and spend (the panel), an oidc one, and Bo signed in from s2.
func passService(t *testing.T) (*Service, *fakeRepos, *clock) {
	t.Helper()
	s, repos, c := newService(t)
	repos.clients["spend"] = domain.OIDCClient{ID: "spend", Name: "Money", Profile: "kipit", RedirectURIs: []string{"https://spend.test/other", "https://spend.test" + appRedirect}}
	repos.clients["vault"] = domain.OIDCClient{ID: "vault", Profile: "oidc", RedirectURIs: []string{"https://vault.test" + appRedirect}}
	repos.users["u2"] = domain.User{Account: accounts.Account{ID: "u2", Email: "bo@b.c"}}
	repos.sessions["s2"] = domain.Session{ID: "s2", UserID: "u2"}
	return s, repos, c
}

// An admin says what a kipit app may do at another, each change audited once; nobody else may, and no other app takes part.
func TestSetCall(t *testing.T) {
	s, repos, _ := passService(t)
	isErr(t, "a member", s.SetCall(ctx, member, "trek", "spend", CallRead), domain.ErrNotAdmin)
	isErr(t, "an unknown app", s.SetCall(ctx, admin, "trek", "nope", CallRead), domain.ErrNotFound)
	isErr(t, "to an oidc app", s.SetCall(ctx, admin, "trek", "vault", CallRead), ErrCall)
	isErr(t, "from an oidc app", s.SetCall(ctx, admin, "vault", "trek", CallRead), ErrCall)
	isErr(t, "itself", s.SetCall(ctx, admin, "trek", "trek", CallRead), ErrCall)
	isErr(t, "a made-up access", s.SetCall(ctx, admin, "trek", "spend", "all"), ErrCall)
	for _, step := range []struct {
		access CallAccess
		want   []AppCall
	}{
		{CallNone, []AppCall{}}, {CallRead, []AppCall{{App: "spend"}}}, {CallRead, []AppCall{{App: "spend"}}},
		{CallWrite, []AppCall{{App: "spend", Write: true}}}, {CallFull, []AppCall{{App: "spend", Write: true, Full: true}}}, {CallNone, []AppCall{}},
	} {
		if err := s.SetCall(ctx, admin, "trek", "spend", step.access); err != nil {
			t.Fatal(err)
		}
		list, err := s.AdminClients(ctx, admin)
		if err != nil || list[0].ID != "trek" || !slices.Equal(list[0].Calls, step.want) || len(list[1].Calls) != 0 {
			t.Errorf("%s: %+v, %v", step.access, list, err)
		}
	}
	var said []string
	for _, e := range repos.audit {
		said = append(said, string(e.Kind)+" "+e.Actor+" "+e.Detail)
	}
	by := string(domain.AuditClientUpdated) + " " + admin.Email + " trek: calls spend "
	if !slices.Equal(said, []string{by + "read", by + "write", by + "full", by + "none"}) {
		t.Errorf("audit %q", said)
	}
}

// A pass is for one app, one person and five minutes, and only what an admin let.
func TestNewPass(t *testing.T) {
	s, repos, c := passService(t)
	ask := PassRequest{Caller: "trek", Subject: "u2", SessionID: "s2", App: "spend"}
	_, err := s.NewPass(ctx, ask)
	isErr(t, "before any admin let it", err, ErrCallRefused)
	if err := s.SetCall(ctx, admin, "trek", "spend", CallRead); err != nil {
		t.Fatal(err)
	}
	p, err := s.NewPass(ctx, ask)
	want := Pass{ID: p.ID, Caller: "trek", Subject: "u2", App: "spend", URL: "https://spend.test", IssuedAt: c.t, ExpiresAt: c.t.Add(5 * time.Minute)}
	if err != nil || p != want || p.ID == "" {
		t.Errorf("pass %+v, %v, want %+v", p, err, want)
	}
	apps, err := s.Callable(ctx, "trek")
	if err != nil || !slices.Equal(apps, []CallableApp{{ID: "spend", Name: "Money", URL: "https://spend.test"}}) {
		t.Errorf("callable %+v, %v", apps, err)
	}
	if apps, err := s.Callable(ctx, "spend"); err != nil || len(apps) != 0 {
		t.Errorf("the other way: %+v, %v", apps, err)
	}

	with := func(f func(*PassRequest)) PassRequest { r := ask; f(&r); return r }
	refused := func(what string, r PassRequest, want error) {
		t.Helper()
		_, err := s.NewPass(ctx, r)
		isErr(t, what, err, want)
	}
	refused("to write", with(func(r *PassRequest) { r.Write = true }), ErrCallRefused)
	refused("the other way", with(func(r *PassRequest) { r.Caller, r.App = "spend", "trek" }), ErrCallRefused)
	refused("an unknown app", with(func(r *PassRequest) { r.App = "nope" }), ErrCallRefused)
	refused("someone else's session", with(func(r *PassRequest) { r.Subject = "u1" }), ErrSessionOver)
	refused("no session", with(func(r *PassRequest) { r.SessionID = "" }), ErrSessionOver)
	refused("a session over", with(func(r *PassRequest) { r.SessionID = "gone" }), ErrSessionOver)

	spend := repos.clients["spend"]
	change := func(f func(*domain.OIDCClient)) { c := spend; f(&c); repos.clients["spend"] = c }
	change(func(c *domain.OIDCClient) { c.MFA = true })
	refused("an app wanting a second factor", ask, ErrPassMFA)
	repos.sessions["s2"] = domain.Session{ID: "s2", UserID: "u2", AMR: []string{"pwd", "otp", "mfa"}}
	if _, err := s.NewPass(ctx, ask); err != nil {
		t.Errorf("with a second factor: %v", err)
	}
	change(func(c *domain.OIDCClient) { c.Restricted = true })
	refused("an app they may not use", ask, ErrPassNoAccess)
	for what, f := range map[string]func(*domain.OIDCClient){
		"no kipit app any more": func(c *domain.OIDCClient) { c.Profile = "oidc" },
		"no known address":      func(c *domain.OIDCClient) { c.RedirectURIs = []string{"https://spend.test/other"} },
	} {
		change(f)
		refused(what, ask, ErrCallRefused)
		if apps, err := s.Callable(ctx, "trek"); err != nil || len(apps) != 0 {
			t.Errorf("%s: callable %+v, %v", what, apps, err)
		}
	}
	repos.clients["spend"] = spend

	banned, at := repos.users["u2"], c.t
	banned.BannedAt = &at
	repos.users["u2"] = banned
	refused("someone banned", ask, ErrSessionOver)
	delete(repos.users, "u2")
	refused("someone deleted", ask, ErrSessionOver)
}

// A full pass is its own permission, one to write isn't enough; it writes, and says who the person is, which others don't.
func TestNewPassFull(t *testing.T) {
	s, repos, _ := passService(t)
	u := repos.users["u2"]
	u.Name, u.Username = "Bo", "bo"
	repos.users["u2"] = u
	ask := PassRequest{Caller: "trek", Subject: "u2", SessionID: "s2", App: "spend", Full: true}
	for _, access := range []CallAccess{CallRead, CallWrite} {
		if err := s.SetCall(ctx, admin, "trek", "spend", access); err != nil {
			t.Fatal(err)
		}
		_, err := s.NewPass(ctx, ask)
		isErr(t, string(access), err, ErrCallRefused)
	}
	if err := s.SetCall(ctx, admin, "trek", "spend", CallFull); err != nil {
		t.Fatal(err)
	}
	p, err := s.NewPass(ctx, ask)
	if err != nil || !p.Full || !p.Write || p.SessionID != "s2" || p.Email != u.Email || p.Email == "" || p.Name != "Bo" || p.Username != "bo" {
		t.Errorf("full %+v, %v", p, err)
	}
	ask.Full, ask.Write = false, true
	if p, err := s.NewPass(ctx, ask); err != nil || p.Full || p.Email != "" || p.SessionID != "" || p.Name != "" {
		t.Errorf("one to write, by an app that may have full ones: %+v, %v", p, err)
	}
	if apps, err := s.Callable(ctx, "trek"); err != nil || len(apps) != 1 || !apps[0].Full || !apps[0].Write {
		t.Errorf("callable %+v, %v", apps, err)
	}
}

// The person must still be let in to the app that asks, too.
func TestNewPassCallerRestricted(t *testing.T) {
	s, _, _ := passService(t)
	if err := s.SetCall(ctx, admin, "trek", "spend", CallWrite); err != nil {
		t.Fatal(err)
	}
	restricted := s.clients["trek"]
	restricted.Restricted = true
	s.clients["trek"] = restricted
	_, err := s.NewPass(ctx, PassRequest{Caller: "trek", Subject: "u2", SessionID: "s2", App: "spend", Write: true})
	isErr(t, "a caller they may not use", err, ErrPassNoAccess)
}

func TestPassesFailing(t *testing.T) {
	for _, method := range []string{"ListAppCalls", "GetClient", "SetAppCall", "DeleteAppCall", "GetSessionByID", "GetUser"} {
		s, repos, _ := passService(t)
		repos.calls = []domain.AppCall{{Caller: "trek", Callee: "spend"}}
		repos.fail[method] = true
		switch method {
		case "SetAppCall":
			isErr(t, method, s.SetCall(ctx, admin, "trek", "spend", CallWrite), errStorage)
		case "DeleteAppCall":
			isErr(t, method, s.SetCall(ctx, admin, "trek", "spend", CallNone), errStorage)
		default:
			_, err := s.NewPass(ctx, PassRequest{Caller: "trek", Subject: "u2", SessionID: "s2", App: "spend"})
			isErr(t, method, err, errStorage)
		}
		if method == "ListAppCalls" || method == "GetClient" {
			_, err := s.Callable(ctx, "trek")
			isErr(t, method+", callable", err, errStorage)
			isErr(t, method+", set", s.SetCall(ctx, admin, "trek", "spend", CallNone), errStorage)
		}
		if method == "ListAppCalls" {
			_, err := s.AdminClients(ctx, admin)
			isErr(t, "the list", err, errStorage)
		}
		if len(repos.audit) != 0 {
			t.Errorf("%s: audited %+v", method, repos.audit)
		}
	}
}
