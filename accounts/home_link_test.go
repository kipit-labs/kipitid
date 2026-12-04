package accounts_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// Linking an account made here to the home provider, as kipitfit and kipitrek had it (their link_test.go).

// A first sign-in with the email of an account made here makes no account and signs no one in: it waits to be linked.
// One with the email of an account the provider signs in as someone else is refused.
func TestSignInHomeNeedsLink(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, false, false)
	_, _, err := e.svc.SignInHome(ctx, bo)
	is(t, "an account made here", err, accounts.ErrLinkRequired)
	e.signIn(t, accounts.Identity{Subject: "sub-ana", Email: "ana@example.com"})
	_, _, err = e.svc.SignInHome(ctx, accounts.Identity{Subject: "sub-eve", Email: "ana@example.com"})
	is(t, "another subject's email", err, accounts.ErrHomeEmailTaken)
	if users, _ := e.repos.ListUsers(ctx); len(users) != 3 || e.identityOf(bo.Subject) != "" || e.sessionsOf(t, me.ID) != 1 {
		t.Errorf("%d users, bo linked to %q", len(users), e.identityOf(bo.Subject))
	}
}

// linkBy links id to the account made here with its email: with a password, or a passkey.
type linkBy func(e *homeEnv, id accounts.Identity) (user, string, error)

func byPassword(password string) linkBy {
	return func(e *homeEnv, id accounts.Identity) (user, string, error) {
		return e.svc.LinkHome(ctx, id, password, "")
	}
}

func byPasskey(credentialID, userOf string) linkBy {
	return func(e *homeEnv, id accounts.Identity) (user, string, error) {
		c, err := e.svc.LinkHomeOptions()
		if err != nil {
			return user{}, "", err
		}
		owner, _ := e.repos.GetUserByEmail(ctx, userOf)
		return e.svc.LinkHomeWithPasskey(ctx, id, c.ID, accountstest.Answer(c.Options, credentialID, owner.ID))
	}
}

// Linking needs the account's password, or one of its passkeys: never the email alone. A right one links the account
// once and signs it in as the provider's, with what the provider said at that sign-in, fresh for ReauthWindow after
// the provider checked who signed in. Its password, passkeys and sessions go.
func TestLinkHome(t *testing.T) {
	for _, tc := range []struct {
		name string
		// authAgo is how long before the link the provider checked the person (negative: its clock is ahead; zero
		// auth time: it didn't say).
		authAgo  time.Duration
		noAuth   bool
		link     linkBy
		passkey  bool
		localOff bool
		setup    func(e *homeEnv, me user)
		id       *accounts.Identity
		want     error
		// later is how long after linking the account deletes itself; fresh is whether that needs no new sign-in.
		later time.Duration
		fresh bool
	}{
		{name: "the right password", link: byPassword(pw), later: 9 * time.Minute, fresh: true},
		{name: "a sign-in at the provider of 5 minutes ago", authAgo: 5 * time.Minute, link: byPassword(pw), later: 6 * time.Minute},
		{name: "a provider's clock ahead", authAgo: -time.Hour, link: byPassword(pw), later: 11 * time.Minute},
		// Stricter than the apps: an auth time not said counts as long ago, not as the link's.
		{name: "no auth time", noAuth: true, link: byPassword(pw), later: time.Minute},
		{name: "its passkey", link: byPasskey("cred-bo", "bo@example.com"), passkey: true, later: 9 * time.Minute, fresh: true},
		{name: "local login off", link: byPassword(pw), localOff: true, later: time.Minute, fresh: true},
		{name: "its passkey with local login off", link: byPasskey("cred-bo", "bo@example.com"), passkey: true, localOff: true,
			later: time.Minute, fresh: true},
		// The password proves the account, and the provider signs it in from now on: no verified email needed.
		{name: "an unverified email", link: byPassword(pw), later: time.Minute, fresh: true,
			setup: func(e *homeEnv, me user) { me.EmailVerifiedAt = nil; e.repos.Put(me) }},
		{name: "a wrong password", link: byPassword("not my password"), want: accounts.ErrWrongCredentials},
		{name: "someone else's passkey", link: byPasskey("cred-admin", "admin@example.com"), passkey: true, want: accounts.ErrPasskeyRefused},
		{name: "someone else's passkey as its own", link: byPasskey("cred-admin", "bo@example.com"), passkey: true, want: accounts.ErrPasskeyRefused},
		{name: "an unknown passkey", link: byPasskey("cred-none", "bo@example.com"), passkey: true, want: accounts.ErrPasskeyRefused},
		{name: "an expired passkey prompt", passkey: true, want: accounts.ErrPasskeyRefused, link: func(e *homeEnv, id accounts.Identity) (user, string, error) {
			c, _ := e.svc.LinkHomeOptions()
			e.clock.Advance(time.Hour)
			id.AuthTime = e.clock.Now()
			me, _ := e.repos.GetUserByEmail(ctx, "bo@example.com")
			return e.svc.LinkHomeWithPasskey(ctx, id, c.ID, accountstest.Answer(c.Options, "cred-bo", me.ID))
		}},
		{name: "no subject", id: &accounts.Identity{Email: bo.Email}, link: byPassword(pw), want: accounts.ErrHomeEmailMissing},
		{name: "a bad email", id: &accounts.Identity{Subject: "sub-bo", Email: "Bo <bo@example.com>"}, link: byPassword(pw), want: accounts.ErrHomeEmailMissing},
		{name: "the account is gone", link: byPassword(pw), want: accounts.ErrLinkExpired,
			setup: func(e *homeEnv, me user) { e.repos.Forget(me.ID) }},
		{name: "the account was linked since", link: byPassword(pw), want: accounts.ErrLinkExpired,
			setup: func(e *homeEnv, me user) {
				_, _ = e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: "sub-eve"})
			}},
		{name: "its passkey, the account linked since", link: byPasskey("cred-bo", "bo@example.com"), passkey: true,
			want: accounts.ErrLinkExpired, setup: func(e *homeEnv, me user) {
				_, _ = e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: "sub-eve"})
			}},
		{name: "the subject got an account since", link: byPassword(pw), want: accounts.ErrLinkExpired,
			setup: func(e *homeEnv, _ user) {
				e.signIn(t, accounts.Identity{Subject: bo.Subject, Email: "bo.new@example.com"})
			}},
		{name: "a banned account", link: byPassword(pw), want: accounts.ErrBanned,
			setup: func(e *homeEnv, me user) { now := e.clock.Now(); me.BannedAt = &now; e.repos.Put(me) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, me, _ := newLinkEnv(t, tc.localOff, false, false)
			if tc.passkey {
				// A passkey of the account's own, and the admin's: added as accounts not made yet are.
				for email, cred := range map[string]string{"bo@example.com": "cred-bo", "admin@example.com": "cred-admin"} {
					u, _ := e.repos.GetUserByEmail(ctx, email)
					if _, err := e.repos.CreatePasskey(ctx, accounts.Passkey{UserID: u.ID, CredentialID: cred, Name: "Key"}); err != nil {
						t.Fatal(err)
					}
				}
			}
			if tc.setup != nil {
				tc.setup(e, me)
			}
			id := withAuthTime(bo, e.clock.Now().Add(-tc.authAgo))
			id.Admin = true
			if tc.noAuth {
				id.AuthTime = time.Time{}
			}
			if tc.id != nil {
				id = *tc.id
			}
			events := len(e.repos.Events())
			u, token, err := tc.link(e, id)
			if !errors.Is(err, tc.want) {
				t.Fatalf("link = %v, want %v", err, tc.want)
			}
			if tc.want != nil {
				if e.identityOf(bo.Subject) == me.ID {
					t.Error("linked")
				}
				if !slices.ContainsFunc(e.repos.Events()[events:], func(ev accounts.AuditEvent) bool {
					return ev.Kind == accounts.AuditExternalRefused || ev.Kind == accounts.AuditSignInFailed
				}) {
					t.Errorf("not audited: %v", e.repos.Kinds()[events:])
				}
				return
			}
			if u.ID != me.ID || u.Name != "Bo" || u.Email != "bo@example.com" || u.PasswordHash != "" || u.MFA || !u.IsAdmin() ||
				e.identityOf(bo.Subject) != me.ID {
				t.Errorf("linked as %+v", u)
			}
			if ps, _ := e.repos.ListPasskeys(ctx, me.ID); len(ps) != 0 {
				t.Errorf("passkeys kept: %+v", ps)
			}
			_, sess := e.session(t, token)
			if sess.UserID != me.ID || sess.IDToken != bo.IDToken || !sess.Admin || !slices.Equal(sess.AMR, []string{"ext"}) {
				t.Errorf("session = %+v", sess)
			}
			// Every session from before (its password's) ended: whoever had the password is out.
			if n := e.sessionsOf(t, me.ID); n != 1 {
				t.Errorf("%d sessions after linking, want only the new one", n)
			}
			if !hasKind(e.repos.Events(), accounts.AuditExternalLinked, "kipitid") {
				t.Errorf("audit %v", e.repos.Kinds())
			}
			e.clock.Advance(tc.later)
			var want error = accounts.ErrReauthRequired
			if tc.fresh {
				want = nil
			}
			if err := e.svc.DeleteMe(ctx, u, sess, ""); !errors.Is(err, want) {
				t.Errorf("delete %v later = %v, want %v", tc.later, err, want)
			}
		})
	}
}

// An account with a second factor passes it before it is handed over: the password alone is the first factor.
func TestLinkHomeSecondFactor(t *testing.T) {
	e, me, token := newLinkEnv(t, false, false, false)
	secret, _, _ := e.enroll(t, token)
	e.clock.Advance(30 * time.Second)
	_, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, e.clock.Now()), pw, "")
	var step *accounts.SecondStep
	if !errors.As(err, &step) || e.identityOf(bo.Subject) != "" {
		t.Fatalf("link = %v, linked to %q", err, e.identityOf(bo.Subject))
	}
	u, token, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	if err != nil || u.ID != me.ID || u.MFA || e.identityOf(bo.Subject) != me.ID {
		t.Fatalf("second step = %+v, %v", u, err)
	}
	if _, sess := e.session(t, token); sess.IDToken != bo.IDToken || !slices.Equal(sess.AMR, []string{"ext"}) {
		t.Errorf("session = %+v", sess)
	}
	if got := e.get(t, me.ID); got.TOTPSecret != "" || got.PasswordHash != "" {
		t.Errorf("kept its factors: %+v", got)
	}
}

// Once linked, the account is the provider's: its password and passkeys no longer sign in, it signs in there as the
// same account, and the provider's groups decide whether it is admin.
func TestLinkedAccount(t *testing.T) {
	e, me, token := newLinkEnv(t, false, false, true)
	if _, _, err := e.svc.LinkHomeWithPasskey(ctx, bo, "nope", nil); !errors.Is(err, accounts.ErrPasskeyRefused) {
		t.Fatalf("a made up ceremony = %v", err)
	}
	c, _ := e.svc.LinkHomeOptions()
	if _, _, err := e.svc.LinkHomeWithPasskey(ctx, bo, c.ID, accountstest.Answer(c.Options, "cred-bo", me.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err == nil {
		t.Error("the password's session still signs in")
	}
	_, _, err := e.svc.Login(ctx, "bo@example.com", pw, "")
	is(t, "password sign-in", err, accounts.ErrWrongCredentials)
	c, _ = e.svc.SignInOptions()
	_, _, err = e.svc.PasskeySignIn(ctx, c.ID, accountstest.Answer(c.Options, "cred-bo", me.ID))
	is(t, "passkey sign-in", err, accounts.ErrPasskeyRefused)
	_, _, err = e.svc.LinkHome(ctx, bo, pw, "")
	is(t, "linked twice", err, accounts.ErrLinkExpired)
	again := bo
	again.Admin = true
	if u, _, _ := e.signIn(t, again); u.ID != me.ID || !u.IsAdmin() {
		t.Errorf("next sign-in = %+v", u)
	}
	if users, _ := e.repos.ListUsers(ctx); len(users) != 2 {
		t.Errorf("%d users", len(users))
	}
}

// A link that loses a race to another one (two browsers, each with its own sign-in at the provider) starts no
// session and links nothing.
func TestLinkHomeRace(t *testing.T) {
	for name, before := range map[string]func(e *homeEnv, me user){
		"the account linked to another subject": func(e *homeEnv, me user) {
			_, _ = e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: "sub-other"})
		},
		"the subject made an account": func(e *homeEnv, _ user) {
			_, _ = e.repos.CreateExternalUser(ctx, user{Account: accounts.Account{Email: "bo2@example.com"}},
				accounts.ExternalIdentity{Issuer: homeIssuer, Subject: bo.Subject})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e, me, _ := newLinkEnv(t, false, false, false)
			e.repos.Racing(func() { e.repos.Racing(nil); before(e, me) })
			_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
			is(t, "link", err, accounts.ErrLinkExpired)
			if e.identityOf(bo.Subject) == me.ID || e.get(t, me.ID).PasswordHash == "" || e.sessionsOf(t, me.ID) != 1 {
				t.Errorf("account %+v, %d sessions", e.get(t, me.ID), e.sessionsOf(t, me.ID))
			}
		})
	}
}

// What the store failing does to a link: nothing is half done that the next try doesn't finish.
func TestLinkHomeStorage(t *testing.T) {
	for _, method := range []string{"GetUserByEmail", "ListIdentities", "GetIdentity", "LinkFirstIdentity", "UpdatePassword",
		"RemoveSecondFactors", "DeleteUserSessions", "GetUser"} {
		t.Run(method, func(t *testing.T) {
			e, _, _ := newLinkEnv(t, false, false, false)
			e.repos.Fail[method] = true
			_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
			is(t, method, err, errStorage)
		})
	}
	// The holder of the subject unreadable.
	e, _, _ := newLinkEnv(t, false, true, false)
	e.k.Sync(homeIssuer, bo.Subject, "Bo")
	e.repos.Fail["GetUser"] = true
	_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
	is(t, "GetUser", err, errStorage)
}

// A link checks a password as a sign-in does: without the client's network the sign-in locks can't count it, so it
// fails closed.
func TestLinkHomeNeedsClient(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, false, false)
	_, _, err := e.svc.LinkHome(context.Background(), bo, pw, "")
	is(t, "no client", err, accounts.ErrNoClient)
	if e.identityOf(bo.Subject) == me.ID {
		t.Error("linked")
	}
}

// An account linked while the provider isn't kipitid owes kipitid a link, as one the provider makes then does (as
// kipitfit's LinkSubject had it): should the provider become kipitid, its sync never widens who sees the account's
// items before kipitid took them. The next sign-in with kipitid connected pays it.
func TestLinkHomeOwesKipitid(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, false, false)
	if _, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, e.clock.Now()), pw, ""); err != nil || !e.get(t, me.ID).LinkOwed {
		t.Fatalf("not kipitid: %v, owed %v", err, e.get(t, me.ID).LinkOwed)
	}
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Kipitid = e.k })
	u, token, err := e.svc.SignInHome(ctx, bo)
	if err != nil || token == "" || u.ID != me.ID || e.get(t, me.ID).LinkOwed || !slices.Equal(e.k.Paid, []string{me.ID}) {
		t.Errorf("once kipitid = %+v, %v, linked %v", e.get(t, me.ID), err, e.k.Paid)
	}

	e, me, _ = newLinkEnv(t, false, true, false)
	if _, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, e.clock.Now()), pw, ""); err != nil || e.get(t, me.ID).LinkOwed {
		t.Errorf("kipitid: %v, owed %v", err, e.get(t, me.ID).LinkOwed)
	}
}

// The link step offers a passkey when the account has one and the app takes passkeys, local login off too: linking
// with one is still open then.
func TestLinkHomePasskeys(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		passkey, localOff    bool
		noWebAuthn, wantKeys bool
	}{
		{name: "a passkey", passkey: true, wantKeys: true},
		{name: "a passkey, local login off", passkey: true, localOff: true, wantKeys: true},
		{name: "no passkey"},
		{name: "no WebAuthn", passkey: true, noWebAuthn: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _, _ := newLinkEnv(t, tc.localOff, false, tc.passkey)
			if tc.noWebAuthn {
				e.svc.SetOptions(func(o *accounts.Options[user]) { o.Passkeys = nil })
			}
			if got, err := e.svc.LinkHomePasskeys(ctx, bo); err != nil || got != tc.wantKeys {
				t.Errorf("= %v, %v; want %v", got, err, tc.wantKeys)
			}
		})
	}
	e, _, _ := newLinkEnv(t, false, false, true)
	if _, err := e.svc.LinkHomePasskeys(ctx, accounts.Identity{Subject: "sub-eve", Email: "eve@example.com"}); !errors.Is(err, accounts.ErrLinkExpired) {
		t.Errorf("no account with that email: %v", err)
	}
}
