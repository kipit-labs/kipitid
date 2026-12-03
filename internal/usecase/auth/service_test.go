package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

// The account rules are the accounts module's, tested there; these are what kipitid adds: providers, branding, the
// apps' groups, each user's kipit settings.

const pw = "correct horse"

type env struct {
	svc    *Service
	repos  *fakeRepos
	clock  *accountstest.Clock
	mailer *accountstest.Mailer
	fed    *fakeFederation
}

// newEnv builds the service on fakes; mail on or off.
func newEnv(t *testing.T, mail bool, opts Options) *env {
	t.Helper()
	c := accountstest.NewClock()
	e := &env{repos: newFakeRepos(c.Now), clock: c, mailer: &accountstest.Mailer{}, fed: &fakeFederation{}}
	var m domain.Mailer
	if mail {
		m = e.mailer
	}
	if opts.SetupToken == "" {
		opts.SetupToken = "setup"
	}
	opts.AppURL = "https://id.example/"
	if opts.Secrets == nil {
		opts.Secrets = accountstest.Secrets{}
	}
	opts.Federation, opts.Now = e.fed, c.Now
	e.svc = NewService(e.repos, accountstest.Hasher{}, m, opts, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := e.svc.InitAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e
}

var ctx = domain.WithClient(context.Background(), domain.Client{UserAgent: "Firefox", IP: "192.0.2.1"})

var usernames atomic.Int64

// fresh is a username no other test account has.
func fresh() string { return fmt.Sprintf("user%d", usernames.Add(1)) }

func (e *env) admin(t *testing.T) domain.User {
	t.Helper()
	u, _, err := e.svc.Setup(ctx, "setup", "Admin@Example.com ", "Admin", fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// member creates an account through an invite and returns it with its session token.
func (e *env) member(t *testing.T, admin domain.User, email, name string) (domain.User, string) {
	t.Helper()
	inv, err := e.svc.CreateInvite(ctx, admin, email, false)
	if err != nil {
		t.Fatal(err)
	}
	u, token, err := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), name, fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	return u, token
}

func (e *env) get(t *testing.T, id string) domain.User {
	t.Helper()
	u, err := e.repos.GetUser(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func is(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

// tokenOf is the token of a link, which it carries in the fragment.
func tokenOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	q, _ := url.ParseQuery(u.Fragment)
	if err != nil || q.Get("token") == "" || u.RawQuery != "" || !strings.HasPrefix(link, "https://id.example/") {
		t.Fatalf("link %q", link)
	}
	return q.Get("token")
}

// enroll turns TOTP on for the account of token and returns its secret, the recovery codes and the session.
func (e *env) enroll(t *testing.T, token string) (string, []string, domain.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := e.svc.BeginTOTP(ctx, u, sess, pw)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := e.svc.EnableTOTP(ctx, u, sess, TOTPCode(setup.Secret, e.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	return setup.Secret, codes, sess
}

// otherKey opens nothing: KIPITID_SECRET_KEY changed or lost.
type otherKey struct{ accountstest.Secrets }

func (otherKey) Open([]byte) ([]byte, error) { return nil, errors.New("wrong key") }

func hasEvent(evs []domain.AuditEvent, kind domain.AuditKind, email, detail string) bool {
	return slices.ContainsFunc(evs, func(e domain.AuditEvent) bool {
		return e.Kind == kind && e.Email == email && e.Detail == detail
	})
}

// The state the pages start from carries kipitid's own: whether kipit apps share it, its branding, its providers.
func TestAuthState(t *testing.T) {
	e := newEnv(t, false, Options{World: true})
	st, err := e.svc.AuthState(ctx, "")
	if err != nil || !st.SetupRequired || !st.World || st.Providers != nil {
		t.Fatalf("fresh state = %+v, %v", st, err)
	}
	e.admin(t)
	e.repos.brand.Name = "Acme ID"
	if st, _ := e.svc.AuthState(ctx, ""); st.SetupRequired || st.Branding.Name != "Acme ID" {
		t.Errorf("state = %+v", st)
	}
	e.repos.Fail["GetSession"] = true
	_, err = e.svc.AuthState(ctx, "token")
	is(t, "storage", err, errStorage)
}

func TestProfile(t *testing.T) {
	e := newEnv(t, false, Options{})
	me := e.admin(t)
	name, fr, lb, public := " Al ", "fr", domain.UnitLb, social.VisibilityPublic
	me, err := e.svc.UpdateMe(ctx, me, Profile{Name: &name, Language: &fr, Unit: &lb, Visibility: &public})
	if err != nil || me.Name != "Al" || me.Language != "fr" || me.Unit != lb || me.Visibility != public {
		t.Fatalf("profile = %+v, %v", me, err)
	}
	if got := e.get(t, me.ID); got.Name != "Al" || got.Visibility != public {
		t.Errorf("stored %+v", got)
	}
	long, de, st, everyone := strings.Repeat("a", 81), "de", domain.Unit("st"), social.Visibility("everyone")
	for _, c := range []struct {
		p    Profile
		want error
	}{
		{Profile{Name: &long}, ErrNameTooLong},
		{Profile{Language: &de}, ErrInvalidLanguage},
		{Profile{Unit: &st}, ErrInvalidUnit},
		{Profile{Visibility: &everyone}, ErrInvalidVisibility},
	} {
		_, err := e.svc.UpdateMe(ctx, me, c.p)
		is(t, "invalid profile", err, c.want)
	}
}

func TestUnknownGroup(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "unknown group", e.svc.SetGroup(ctx, admin, ana.ID, "kipitrek:admin", true), ErrUnknownGroup)
	is(t, "member", e.svc.SetGroup(ctx, ana, admin.ID, "kipitrek:admin", true), ErrNotAdmin)
	if err := e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, true); err != nil || !e.get(t, ana.ID).IsAdmin() {
		t.Fatalf("grant admin: %v", err)
	}
}

func TestAppGroups(t *testing.T) {
	e := newEnv(t, false, Options{Groups: func(context.Context) ([]string, error) { return []string{domain.GroupAdmin, "jellyfin:user"}, nil }})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	gs, err := e.svc.AdminGroups(ctx, admin)
	if err != nil || !slices.Equal(gs, []string{domain.GroupAdmin, "jellyfin:user"}) {
		t.Fatalf("groups = %v, %v", gs, err)
	}
	_, err = e.svc.AdminGroups(ctx, ana)
	is(t, "member lists the groups", err, ErrNotAdmin)
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:user", true); err != nil {
		t.Fatal(err)
	}
	is(t, "undeclared", e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:old", true), ErrUnknownGroup)
	is(t, "not an app's", e.svc.SetGroup(ctx, admin, ana.ID, "old", false), ErrUnknownGroup)
	_ = e.repos.SetGroup(ctx, ana.ID, "jellyfin:old", true) // declared once
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:old", false); err != nil {
		t.Fatal(err)
	}
	if got := e.get(t, ana.ID).Groups; !slices.Equal(got, []string{"jellyfin:user"}) {
		t.Errorf("Ana's groups = %v", got)
	}
	if !hasEvent(e.repos.Events(), domain.AuditGroupAdded, "ana@b.c", "jellyfin:user") {
		t.Error("no audit event")
	}
}

func TestAppGroupsFailing(t *testing.T) {
	e := newEnv(t, false, Options{Groups: func(context.Context) ([]string, error) { return nil, errStorage }})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "grant", e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, true), errStorage)
	_, err := e.svc.AdminGroups(ctx, admin)
	is(t, "list", err, errStorage)
}

// A passkey-only instance offers no password among the ways in.
func TestIdentitiesPasswordsOff(t *testing.T) {
	e := newEnv(t, false, Options{})
	ana := e.admin(t)
	if ids, err := e.svc.Identities(ctx, ana); err != nil || !ids.Password {
		t.Errorf("identities %+v, %v", ids, err)
	}
	e.svc.opts.PasswordsOff = true
	if ids, err := e.svc.Identities(ctx, ana); err != nil || ids.Password {
		t.Errorf("identities %+v, %v", ids, err)
	}
}

var _ accounts.Repo[domain.User] = (*fakeRepos)(nil)
