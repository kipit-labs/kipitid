package provider

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	grafana = domain.OIDCClient{ID: "grafana", Profile: "oidc", Name: "Grafana", Secrets: []string{secret},
		RedirectURIs: []string{"https://grafana.example.com/login"}}
	immich = domain.OIDCClient{ID: "immich", Profile: "oidc", SkipConsent: true, Secrets: []string{secret},
		RedirectURIs: []string{"https://photos.example.com/login"}}
)

// consentService serves a kipit app, an oidc one and an oidc one that skips consent.
func consentService(t *testing.T) (*Service, *fakeRepos, *clock) {
	t.Helper()
	s, repos, c := newService(t)
	s = NewService(repos, fakeCrypt{"k"}, []domain.OIDCClient{trek, grafana, immich}, s.log)
	s.now = c.now
	return s, repos, c
}

// signIn makes a request of client for scopes, prompt=consent if asked, and completes it as Ana.
func signIn(t *testing.T, s *Service, repos *fakeRepos, c *clock, client string, promptConsent bool, scopes ...string) error {
	t.Helper()
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: client, RedirectURI: "https://x.example.com/cb", Scopes: scopes,
		CodeChallenge: challenge, PromptConsent: promptConsent}, "S256", browser)
	if err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Second)
	_, err = s.Complete(ctx, r.ID, browser, repos.users["u1"], domain.Session{CreatedAt: c.t})
	return err
}

// An oidc app gets a code once the person granted it what it asks, and asks again for more or with prompt=consent;
// a kipit app never asks; an app that skips consent gets its grant recorded without asking.
func TestConsent(t *testing.T) {
	for name, c := range map[string]struct {
		client  string
		granted []string // Ana's grant before the sign-in, nil for none
		prompt  bool
		scopes  []string
		asked   bool
	}{
		"a kipit app":                     {"trek", nil, false, []string{"openid", "kipit"}, false},
		"an oidc app, no grant":           {"grafana", nil, false, []string{"openid"}, true},
		"an oidc app, granted":            {"grafana", []string{"email", "openid"}, false, []string{"openid", "email"}, false},
		"an oidc app asking for more":     {"grafana", []string{"openid"}, false, []string{"openid", "email"}, true},
		"an oidc app with prompt=consent": {"grafana", []string{"openid"}, true, []string{"openid"}, true},
		"an app skipping consent":         {"immich", nil, true, []string{"openid", "email"}, false},
	} {
		s, repos, clk := consentService(t)
		if c.granted != nil {
			repos.grants["u1 "+c.client] = domain.Grant{UserID: "u1", ClientID: c.client, Scopes: c.granted, At: clk.t.Add(-time.Minute)}
		}
		err := signIn(t, s, repos, clk, c.client, c.prompt, c.scopes...)
		if c.asked {
			isErr(t, name, err, ErrConsentRequired)
		} else if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Consenting records the grant, audited, and the request completes; the next sign-in doesn't ask, until the person
// revokes the app from their account page.
func TestConsentGrantAndRevoke(t *testing.T) {
	s, repos, c := consentService(t)
	u := repos.users["u1"]
	r, err := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "grafana", RedirectURI: grafana.RedirectURIs[0],
		Scopes: []string{"openid", "email"}, CodeChallenge: challenge}, "S256", browser)
	if err != nil {
		t.Fatal(err)
	}
	screen, err := s.ConsentScreen(ctx, r.ID, browser)
	if err != nil || screen.App != "Grafana" || screen.Host != "grafana.example.com" || !slices.Equal(screen.Scopes, []string{"email", "openid"}) {
		t.Fatalf("screen = %+v, %v", screen, err)
	}
	_, err = s.ConsentScreen(ctx, r.ID, "another browser")
	isErr(t, "another browser's screen", err, ErrRequestGone)
	isErr(t, "another browser's consent", s.Consent(ctx, r.ID, "another browser", u), ErrRequestGone)
	if err := s.Consent(ctx, r.ID, browser, u); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Complete(ctx, r.ID, browser, u, domain.Session{CreatedAt: c.t}); err != nil {
		t.Fatalf("complete after consent: %v", err)
	}
	if err := signIn(t, s, repos, c, "grafana", false, "openid"); err != nil {
		t.Errorf("a granted app asked again: %v", err)
	}
	if err := signIn(t, s, repos, c, "immich", false, "openid"); err != nil {
		t.Fatal(err)
	}
	apps, err := s.Apps(ctx, u)
	if err != nil || len(apps) != 2 || apps[0].ID != "immich" || apps[0].Name != "immich" || !apps[0].SkipsConsent ||
		apps[1].Name != "Grafana" || apps[1].SkipsConsent || !slices.Equal(apps[1].Scopes, []string{"email", "openid"}) {
		t.Fatalf("apps = %+v, %v", apps, err)
	}

	if err := s.RevokeApp(ctx, u, "grafana"); err != nil {
		t.Fatal(err)
	}
	isErr(t, "revoke twice", s.RevokeApp(ctx, u, "grafana"), domain.ErrNotFound)
	isErr(t, "after revoking", signIn(t, s, repos, c, "grafana", false, "openid"), ErrConsentRequired)
	var details []string
	for _, e := range repos.audit {
		details = append(details, string(e.Kind)+" "+e.Detail)
	}
	if want := []string{"consent_granted grafana: email openid", "consent_granted immich: openid, skipped",
		"consent_revoked grafana"}; !slices.Equal(details, want) {
		t.Errorf("audit = %q", details)
	}

	// A grant of an app since gone from the clients keeps its id.
	repos.grants["u1 gone"] = domain.Grant{UserID: "u1", ClientID: "gone", At: c.t.Add(time.Hour)}
	if apps, _ := s.Apps(ctx, u); apps[0].Name != "gone" {
		t.Errorf("a gone app = %+v", apps[0])
	}
}

func TestConsentStorageFailing(t *testing.T) {
	for _, method := range []string{"GetGrant", "SaveGrant"} {
		s, repos, c := consentService(t)
		repos.fail[method] = true
		isErr(t, method+" at sign-in", signIn(t, s, repos, c, "immich", false, "openid"), errStorage)
		r, _ := s.NewAuthRequest(ctx, domain.AuthRequest{ClientID: "grafana", CodeChallenge: challenge}, "S256", browser)
		isErr(t, method+" at consent", s.Consent(ctx, r.ID, browser, repos.users["u1"]), errStorage)
	}
	s, repos, _ := consentService(t)
	repos.fail["ListGrants"] = true
	_, err := s.Apps(ctx, repos.users["u1"])
	isErr(t, "ListGrants", err, errStorage)
	repos.fail["DeleteGrant"] = true
	isErr(t, "DeleteGrant", s.RevokeApp(ctx, repos.users["u1"], "grafana"), errStorage)
	r := newRequest(t, s)
	if err := s.Consent(ctx, r.ID, browser, repos.users["u1"]); err != nil || len(repos.grants) != 0 {
		t.Errorf("a kipit app's consent: %v, %v", err, repos.grants)
	}
}
