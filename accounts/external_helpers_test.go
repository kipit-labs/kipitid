package accounts_test

import (
	"net/url"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

const (
	idp      = "https://idp.test"
	callback = "/api/auth/external/callback"
)

var errStorage = accountstest.ErrStorage

type extEnv struct {
	*env
	fed        *accountstest.Federation
	admin      user
	link, make accounts.Provider
	ana        user
	anaToken   string
}

// newExtEnv has two providers: a link-only one Ana has linked, and one that creates accounts at home.test.
func newExtEnv(t *testing.T) *extEnv {
	t.Helper()
	return newExtEnvMail(t, false)
}

// newExtEnvMail is newExtEnv, mail on or off.
func newExtEnvMail(t *testing.T, mail bool) *extEnv {
	t.Helper()
	fed := &accountstest.Federation{}
	e := &extEnv{env: newEnv(t, mail, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}, Federation: fed, ProviderCallback: callback}), fed: fed}
	e.admin = e.env.admin(t)
	e.ana, e.anaToken = e.member(t, e.admin, "ana@b.c", "Ana")
	e.link = e.provider("Google", idp, accounts.ProviderLinkOnly)
	e.link.ClientSecret = []byte("sealed:s3cret")
	e.repos.PutProvider(e.link)
	e.make = e.provider("Home", "https://auth.home.test", accounts.ProviderCreate, "home.test")
	if _, err := e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: e.ana.ID, Issuer: idp, Subject: "ana-sub"}); err != nil {
		t.Fatal(err)
	}
	return e
}

// provider adds a provider, as the app's screens do.
func (e *env) provider(name, issuer string, policy accounts.ProviderPolicy, domains ...string) accounts.Provider {
	return e.repos.AddProvider(accounts.Provider{Name: name, Issuer: issuer, ClientID: "app", ClientSecret: []byte("sealed:s"),
		Policy: policy, Domains: domains})
}

// start starts signing in at providerID from page, signed out.
func (e *extEnv) start(t *testing.T, providerID, page string) accounts.ExternalStart {
	t.Helper()
	st, err := e.svc.StartExternal(ctx, providerID, page, "")
	if err != nil || st.URL == "" || st.State == "" {
		t.Fatalf("start: %+v, %v", st, err)
	}
	return st
}

// finish comes back from the provider to the browser that started st.
func (e *extEnv) finish(t *testing.T, st accounts.ExternalStart) (accounts.ExternalDone[user], error) {
	t.Helper()
	return e.svc.FinishExternal(ctx, st.State, url.Values{"state": {st.State}, "code": {"code"}})
}

// signedIn checks done signed someone in, and returns the session it made.
func (e *env) signedIn(t *testing.T, done accounts.ExternalDone[user], err error) accounts.Session {
	t.Helper()
	if err != nil || done.Session == "" {
		t.Fatalf("not signed in: %+v, %v", done, err)
	}
	_, sess := e.session(t, done.Session)
	return sess
}

// session is the live session of token.
func (e *env) session(t *testing.T, token string) (user, accounts.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	return u, sess
}

// lastEvent is the last audit event recorded.
func (e *env) lastEvent() accounts.AuditEvent { return e.repos.Events()[len(e.repos.Events())-1] }

// zoe is an account a provider made: no password, signed in through Home with token.
func (e *extEnv) zoe(t *testing.T) (zoe user, sess accounts.Session, token string) {
	t.Helper()
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, AuthTime: e.clock.Now()}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	return done.User, e.signedIn(t, done, err), done.Session
}

// confirm has the session sign in again at p, as the one linked to the account.
func (e *extEnv) confirm(t *testing.T, me user, sess accounts.Session, p accounts.Provider, subject string) error {
	t.Helper()
	st, err := e.svc.StartConfirm(ctx, me, sess, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.fed.Identity = accounts.Identity{Subject: subject, AuthTime: e.clock.Now()}
	_, err = e.finish(t, st)
	return err
}
