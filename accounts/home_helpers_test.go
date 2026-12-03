package accounts_test

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

const homeIssuer = "https://id.example.com"

// ana and bo are people at the home provider; bo also has an account made here, before it (newLinkEnv).
var (
	ana = accounts.Identity{Subject: "sub-ana", Email: " Ana@Example.com", Name: "Ana", IDToken: "id-token-1"}
	bo  = accounts.Identity{Subject: "sub-bo", Email: "Bo@Example.com", Name: "Bo at kipitid", IDToken: "id-token-bo"}
)

type homeEnv struct {
	*env
	home accounts.Provider
	k    *accountstest.Kipitid[user]
}

// newHomeEnv is an app whose home provider is kipitid (connected: its world synced, kipitid set), with local login
// off or on and mail on.
func newHomeEnv(t *testing.T, localOff, connected bool) *homeEnv {
	t.Helper()
	home := accounts.Provider{Name: "kipitid", Issuer: homeIssuer}
	e := &homeEnv{env: newEnv(t, true, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}, Home: &home}), home: home}
	e.repos.AddProvider(home) // the fake keeps identities of a provider's issuer only
	e.k = accountstest.NewKipitid(e.repos)
	e.svc.SetOptions(func(o *accounts.Options[user]) {
		o.LocalOff = localOff
		if connected {
			o.Kipitid = e.k
		}
	})
	return e
}

// newLinkEnv has the admin, and bo's account made here with the password pw (and the passkey "cred-bo" when
// passkey, a second factor), with its session token.
func newLinkEnv(t *testing.T, localOff, connected, passkey bool) (*homeEnv, user, string) {
	t.Helper()
	e := newHomeEnv(t, false, connected)
	admin := e.admin(t)
	me, token := e.member(t, admin, "bo@example.com", "Bo")
	if passkey {
		e.addPasskey(t, token, "cred-bo", "Key")
	}
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.LocalOff = localOff })
	return e, me, token
}

// signIn signs id in at the home provider, and returns the account and its session.
func (e *homeEnv) signIn(t *testing.T, id accounts.Identity) (user, accounts.Session, string) {
	t.Helper()
	u, token, err := e.svc.SignInHome(ctx, id)
	if err != nil {
		t.Fatalf("sign-in of %s: %v", id.Subject, err)
	}
	_, sess := e.session(t, token)
	return u, sess, token
}

// identityOf is who the home provider's subject signs in as, "" for none.
func (e *homeEnv) identityOf(subject string) string {
	i, err := e.repos.GetIdentity(ctx, homeIssuer, subject)
	if err != nil {
		return ""
	}
	return i.UserID
}

// sessionsOf counts the live sessions of account id.
func (e *homeEnv) sessionsOf(t *testing.T, id string) int {
	t.Helper()
	ss, err := e.repos.ListSessions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return len(ss)
}

// putSession stores a session of account id with token, signed in amr ways at at.
func (e *homeEnv) putSession(t *testing.T, id, token string, at time.Time, admin bool, amr ...string) {
	t.Helper()
	if err := e.repos.CreateSession(ctx, accounts.Session{ID: token, TokenHash: accounts.HashToken(token), UserID: id, CreatedAt: at,
		LastUsedAt: e.clock.Now(), ExpiresAt: e.clock.Now().Add(time.Hour), AMR: amr, Admin: admin}); err != nil {
		t.Fatal(err)
	}
}

func withAuthTime(id accounts.Identity, at time.Time) accounts.Identity {
	id.AuthTime = at
	return id
}

// enrolledBefore gives account id an authenticator app, as one added before the home provider's accounts stopped
// adding factors of their own, and returns its secret.
func (e *homeEnv) enrolledBefore(t *testing.T, id string) string {
	t.Helper()
	const secret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"
	sealed, _ := accountstest.Secrets{}.Seal([]byte(secret))
	if err := e.repos.SetTOTP(ctx, id, base64.StdEncoding.EncodeToString(sealed), nil); err != nil {
		t.Fatal(err)
	}
	return secret
}
