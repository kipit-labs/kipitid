package accounts_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

const pw = "correct horse"

// user stands for an app's user type: the account and the app's own settings, which the module carries along.
type user struct {
	accounts.Account
	Unit string `json:"unit"`
}

func account(u *user) *accounts.Account { return &u.Account }

type env struct {
	svc    *accounts.Service[user]
	repos  *accountstest.Fake[user]
	clock  *accountstest.Clock
	mailer *accountstest.Mailer
}

// newEnv builds the service on fakes, as kipitid does (usernames, its name); mail on or off.
func newEnv(t *testing.T, mail bool, opts accounts.Options[user]) *env {
	t.Helper()
	c := accountstest.NewClock()
	e := &env{repos: accountstest.NewFake(account, c.Now), clock: c, mailer: &accountstest.Mailer{}}
	opts.Account, opts.Hasher, opts.Now, opts.Name, opts.Usernames = account, accountstest.Hasher{}, c.Now, "kipitid", true
	if mail {
		opts.Mailer = e.mailer
	}
	if opts.SetupToken == "" {
		opts.SetupToken = "setup"
	}
	opts.AppURL = "https://id.example/"
	if opts.RecoveryCommand == "" {
		opts.RecoveryCommand = "kipitid recovery-link"
	}
	if opts.Secrets == nil {
		opts.Secrets = accountstest.Secrets{}
	}
	opts.Providers = e.repos
	e.svc = accounts.New[user](e.repos, opts)
	if err := e.svc.InitAuth(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e
}

var ctx = accounts.WithClient(context.Background(), accounts.Client{UserAgent: "Firefox", IP: "192.0.2.1"})

var usernames atomic.Int64

// fresh is a username no other test account has.
func fresh() string { return fmt.Sprintf("user%d", usernames.Add(1)) }

func (e *env) admin(t *testing.T) user {
	t.Helper()
	u, _, err := e.svc.Setup(ctx, "setup", "Admin@Example.com ", "Admin", fresh(), pw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// member creates an account through an invite and returns it with its session token.
func (e *env) member(t *testing.T, admin user, email, name string) (user, string) {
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

// get is the account as stored.
func (e *env) get(t *testing.T, id string) user {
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

func tokenOf(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	q, _ := url.ParseQuery(u.Fragment)
	if err != nil || q.Get("token") == "" || u.RawQuery != "" || !strings.HasPrefix(link, "https://id.example/") {
		t.Fatalf("link %q", link)
	}
	return q.Get("token")
}

func linkIn(body string) string {
	for _, f := range strings.Fields(body) {
		if strings.HasPrefix(f, "https://") {
			return f
		}
	}
	return ""
}

func hasKind(evs []accounts.AuditEvent, kind accounts.AuditKind, detail string) bool {
	return slices.ContainsFunc(evs, func(e accounts.AuditEvent) bool { return e.Kind == kind && e.Detail == detail })
}

// enroll turns TOTP on for the account of token, and returns its secret, recovery codes and session.
func (e *env) enroll(t *testing.T, token string) (string, []string, accounts.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := e.svc.BeginTOTP(ctx, u, sess, pw)
	if err != nil {
		t.Fatal(err)
	}
	codes, err := e.svc.EnableTOTP(ctx, u, sess, accounts.TOTPCode(setup.Secret, e.clock.Now()))
	if err != nil {
		t.Fatal(err)
	}
	_, sess, _ = e.svc.Authenticate(ctx, token)
	return setup.Secret, codes, sess
}

// secondStep signs in to email with the password, which asks for a second factor.
func (e *env) secondStep(t *testing.T, email string) *accounts.SecondStep {
	t.Helper()
	_, _, err := e.svc.Login(ctx, email, pw, "")
	var step *accounts.SecondStep
	if !errors.As(err, &step) || step.Token == "" {
		t.Fatalf("login: %v", err)
	}
	return step
}

// addPasskey adds the passkey id to the account of token.
func (e *env) addPasskey(t *testing.T, token, id, name string) accounts.NewPasskey {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.PasskeyOptions(ctx, u, sess, pw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.AddPasskey(ctx, u, sess, c.ID, name, accountstest.Answer(c.Options, id, u.ID))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// newPasskey makes the passkey id for an account not made yet.
func (e *env) newPasskey(t *testing.T, id string) accounts.PasskeyAnswer {
	t.Helper()
	c, err := e.svc.NewAccountOptions("ana@b.c", "Ana")
	if err != nil {
		t.Fatal(err)
	}
	return accounts.PasskeyAnswer{Ceremony: c.ID, Name: " Phone ", Credential: accountstest.Answer(c.Options, id, "")}
}

// signsIn checks token is a session signed in with a passkey, and returns its account.
func (e *env) signsIn(t *testing.T, what, token string) user {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil || !u.MFA || !slices.Equal(sess.AMR, []string{"hwk", "mfa"}) || sess.MFAAt == nil {
		t.Fatalf("%s: %+v %+v, %v", what, u, sess, err)
	}
	return u
}
