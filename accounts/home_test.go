package accounts_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The home provider's sign-ins, as kipitfit and kipitrek had them (their oidc_test.go).

// The first sign-in makes the account, keyed by issuer and subject; the next ones find it, whatever the email says
// now, and bring it along. The provider's groups set admin each time, and only the sessions it said admin in act as one. The session
// keeps the ID token for signing out there, and the provider's session for being signed out from it.
func TestSignInHome(t *testing.T) {
	e := newHomeEnv(t, false, false)
	e.admin(t) // another admin: the provider can take ana's back
	u, sess, token := e.signIn(t, ana)
	if u.Email != "ana@example.com" || u.Name != "Ana" || u.IsAdmin() || u.PasswordHash != "" || e.identityOf("sub-ana") != u.ID {
		t.Fatalf("first sign-in = %+v", u)
	}
	if sess.IDToken != "id-token-1" || sess.Admin || !slices.Equal(sess.AMR, []string{"ext"}) {
		t.Errorf("session = %+v", sess)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != accounts.AuditRegistered || ev.Email != "ana@example.com" || ev.Detail != "kipitid" {
		t.Errorf("audit %+v", ev)
	}
	again := ana
	again.Email, again.Admin, again.IDToken, again.SID = "other@example.com", true, "id-token-2", "sid-2"
	u2, sess2, token2 := e.signIn(t, again)
	if u2.ID != u.ID || !u2.IsAdmin() || !e.get(t, u.ID).IsAdmin() || e.get(t, u.ID).Email != "other@example.com" {
		t.Fatalf("second sign-in = %+v", u2)
	}
	if sess2.IDToken != "id-token-2" || sess2.SID != "sid-2" || !sess2.Admin {
		t.Errorf("admin session = %+v", sess2)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != accounts.AuditGroupAdded || ev.Actor != "kipitid" || ev.Detail != accounts.GroupAdmin {
		t.Errorf("audit %+v", ev)
	}
	if me, _ := e.session(t, token2); !me.IsAdmin() {
		t.Error("the admin session isn't admin")
	}
	if me, _ := e.session(t, token); me.IsAdmin() {
		t.Error("a session the provider didn't say admin in acts as one")
	}
	e.signIn(t, ana)
	if e.get(t, u.ID).IsAdmin() {
		t.Error("admin not taken back")
	}
	if users, _ := e.repos.ListUsers(ctx); len(users) != 2 {
		t.Errorf("%d users", len(users))
	}
}

// The provider's groups decide who is admin, the last admin too: a sign-in it no longer says admin in takes admin
// away, and the sessions it started as admin before stop acting as one.
func TestSignInHomeLastAdmin(t *testing.T) {
	e := newHomeEnv(t, true, false)
	admin := ana
	admin.Admin = true
	u, _, before := e.signIn(t, admin)
	e.clock.Advance(time.Minute)
	_, _, token := e.signIn(t, ana)
	if e.get(t, u.ID).IsAdmin() {
		t.Error("the last admin stays one")
	}
	for _, tok := range []string{before, token} {
		if me, _ := e.session(t, tok); me.IsAdmin() {
			t.Error("a session acts as admin")
		}
	}
	// The store failing to write it signs no one in.
	e.repos.Fail["SetProviderAdmin"] = true
	if _, _, err := e.svc.SignInHome(ctx, admin); !errors.Is(err, errStorage) || e.get(t, u.ID).IsAdmin() {
		t.Errorf("SetProviderAdmin failing: %v", err)
	}
}

// Emails aren't verified at the provider: one matching an account made here is never linked by itself; one the
// provider signs in as someone else is refused. Registration settings don't apply; a banned account stays out.
func TestSignInHomeRefuses(t *testing.T) {
	e := newHomeEnv(t, false, false)
	if _, _, err := e.svc.Setup(ctx, "setup", "ana@example.com", "Ana", fresh(), pw); err != nil {
		t.Fatal(err)
	}
	cy, _, _ := e.signIn(t, accounts.Identity{Subject: "sub-cy", Email: "cy@example.com"})
	if err := e.svc.Ban(ctx, e.get(t, e.identityOfEmail(t, "ana@example.com")), cy.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		id   accounts.Identity
		want error
	}{
		"an account made here": {ana, accounts.ErrLinkRequired},
		"no email":             {accounts.Identity{Subject: "s"}, accounts.ErrHomeEmailMissing},
		"a bad email":          {accounts.Identity{Subject: "s", Email: "Bo <bo@example.com>"}, accounts.ErrHomeEmailMissing},
		"no subject":           {accounts.Identity{Email: "bo@example.com"}, accounts.ErrHomeEmailMissing},
		"another issuer":       {accounts.Identity{Issuer: "https://evil.example", Subject: "s", Email: "bo@example.com"}, accounts.ErrHomeEmailMissing},
		"another's email":      {accounts.Identity{Subject: "sub-eve", Email: "cy@example.com"}, accounts.ErrHomeEmailTaken},
		"a banned account":     {accounts.Identity{Subject: "sub-cy", Email: "cy@example.com"}, accounts.ErrBanned},
	} {
		_, _, err := e.svc.SignInHome(ctx, tc.id)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
		var ce *accounts.Error
		errors.As(tc.want, &ce)
		if ev := e.lastEvent(); ev.Kind != accounts.AuditExternalRefused || ev.Detail != "kipitid: "+ce.Code {
			t.Errorf("%s: audit %+v", name, ev)
		}
	}
	if users, _ := e.repos.ListUsers(ctx); len(users) != 2 {
		t.Errorf("%d users", len(users))
	}
}

// identityOfEmail is the ID of the account with email.
func (e *homeEnv) identityOfEmail(t *testing.T, email string) string {
	t.Helper()
	u, err := e.repos.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// A name too long for the app is cut, not refused: the person can't fix it here.
func TestSignInHomeLongName(t *testing.T) {
	e := newHomeEnv(t, false, false)
	u, _, _ := e.signIn(t, accounts.Identity{Subject: "s", Email: "bo@example.com", Name: strings.Repeat("é", 300)})
	if n := len([]rune(u.Name)); n != accounts.MaxName {
		t.Errorf("name has %d characters", n)
	}
}

// Two first sign-ins of a new person at once make one account; the second finds it.
func TestSignInHomeRace(t *testing.T) {
	e := newHomeEnv(t, false, false)
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if _, err := e.repos.CreateExternalUser(ctx, user{Account: accounts.Account{Email: "ana@example.com"}},
			accounts.ExternalIdentity{Issuer: homeIssuer, Subject: ana.Subject}); err != nil {
			t.Fatal(err)
		}
	})
	u, _, _ := e.signIn(t, ana)
	if users, _ := e.repos.ListUsers(ctx); len(users) != 1 || u.ID != e.identityOf(ana.Subject) {
		t.Errorf("raced sign-in = %+v (%d users)", u, len(users))
	}
}

// A subject is the provider's: the same one from another issuer (a provider swapped in the config) is someone else.
func TestSignInHomeIssuer(t *testing.T) {
	e := newHomeEnv(t, false, false)
	other := e.provider("Other", "https://other.example", accounts.ProviderLinkOnly)
	someone, err := e.repos.CreateExternalUser(ctx, user{Account: accounts.Account{Email: "someone@other.example"}},
		accounts.ExternalIdentity{Issuer: other.Issuer, Subject: ana.Subject})
	if err != nil {
		t.Fatal(err)
	}
	me, _, _ := e.signIn(t, ana)
	if me.ID == someone.ID || e.identityOf(ana.Subject) != me.ID {
		t.Fatalf("signed in as %+v", me)
	}
	if again, _, _ := e.signIn(t, ana); again.ID != me.ID {
		t.Errorf("next sign-in as %+v", again)
	}
}

// With local login off, the provider is the only way in: no setup, sign-up, password, passkey, invite, reset or
// recovery.
func TestLocalLoginOff(t *testing.T) {
	e := newHomeEnv(t, true, false)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Registration = true })
	st, err := e.svc.State(ctx, "")
	if err != nil || st.SetupRequired || st.RegistrationOpen || st.Passkeys || !st.LocalOff {
		t.Fatalf("state = %+v, %v", st, err)
	}
	admin, _, _ := e.signIn(t, accounts.Identity{Subject: "s", Email: "admin@example.com", Admin: true})
	if st, _ := e.svc.State(ctx, ""); st.RegistrationOpen {
		t.Errorf("registration open: %+v", st)
	}
	for name, call := range map[string]func() error{
		"setup":    func() error { _, _, err := e.svc.Setup(ctx, "setup", "a@example.com", "", fresh(), pw); return err },
		"login":    func() error { _, _, err := e.svc.Login(ctx, "admin@example.com", pw, ""); return err },
		"register": func() error { _, _, err := e.svc.Register(ctx, "b@example.com", "B", fresh(), pw); return err },
		"sign-up":  func() error { return e.svc.SignUp(ctx, "b@example.com", "B", fresh(), pw, "") },
		"invite":   func() error { _, err := e.svc.CreateInvite(ctx, admin, "c@example.com", false); return err },
		"accept":   func() error { _, _, err := e.svc.AcceptInvite(ctx, "token", "C", fresh(), pw); return err },
		"invite through a provider": func() error {
			_, err := e.svc.StartExternalInvite(ctx, "any", "token", "C", fresh())
			return err
		},
		"forgot":  func() error { return e.svc.RequestPasswordReset(ctx, "admin@example.com") },
		"reset":   func() error { _, _, err := e.svc.ResetPassword(ctx, "token", pw, ""); return err },
		"recover": func() error { _, err := e.svc.RecoverOptions(ctx, "token"); return err },
		"passkey": func() error { _, err := e.svc.SignInOptions(); return err },
		"passkey answer": func() error {
			_, _, err := e.svc.PasskeySignIn(ctx, "ceremony", nil)
			return err
		},
	} {
		if err := call(); !errors.Is(err, accounts.ErrLocalLoginOff) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Local login on, the provider is offered next to passwords.
func TestLocalLoginOn(t *testing.T) {
	e := newHomeEnv(t, false, false)
	st, err := e.svc.State(ctx, "")
	if err != nil || !st.SetupRequired || st.LocalOff || !st.Passkeys {
		t.Fatalf("state = %+v, %v", st, err)
	}
}

// An account the provider signs in deletes itself after a fresh sign-in there, within ReauthWindow of when the
// provider says the person last proved who they are, never on an old session nor on someone else's.
func TestDeleteMeAtHome(t *testing.T) {
	for _, tc := range []struct {
		name string
		// authAgo is how long before the sign-in the provider last checked the person (negative: its clock is
		// ahead); later is how long after the sign-in they delete.
		authAgo, later time.Duration
		others         bool // with another account's session
		want           error
	}{
		{name: "right after a fresh sign-in"},
		{name: "nine minutes later", later: 9 * time.Minute},
		{name: "eleven minutes later", later: 11 * time.Minute, want: accounts.ErrReauthRequired},
		{name: "a sign-in on an old check at the provider", authAgo: time.Hour, want: accounts.ErrReauthRequired},
		{name: "the provider's clock ahead", authAgo: -time.Hour, later: 11 * time.Minute, want: accounts.ErrReauthRequired},
		{name: "another account's fresh session", others: true, want: accounts.ErrReauthRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHomeEnv(t, false, false)
			me, sess, _ := e.signIn(t, withAuthTime(ana, e.clock.Now().Add(-tc.authAgo)))
			if tc.others {
				_, sess, _ = e.signIn(t, accounts.Identity{Subject: "sub-bo", Email: "bo@example.com", AuthTime: e.clock.Now()})
			}
			e.clock.Advance(tc.later)
			if err := e.svc.DeleteMe(ctx, me, sess, ""); !errors.Is(err, tc.want) {
				t.Fatalf("delete = %v, want %v", err, tc.want)
			}
			if _, err := e.repos.GetUser(ctx, me.ID); (err == nil) != (tc.want != nil) {
				t.Errorf("kept: %v", err == nil)
			}
		})
	}
}

// An account the provider signs in signs in only there, local login on too: someone who made it with another
// person's email at kipitid can't hand it to them through a reset here, nor use a password set some other way.
func TestHomeAccountNoLocalLogin(t *testing.T) {
	e := newHomeEnv(t, false, false)
	me, _, _ := e.signIn(t, ana)
	if err := e.svc.RequestPasswordReset(ctx, "ana@example.com"); err != nil {
		t.Errorf("forgot = %v, want the same answer as for anyone", err)
	}
	e.svc.Wait()
	if _, err := e.repos.GetReset(ctx, me.ID); len(e.mailer.Sent) != 0 || !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("sent %+v, reset %v", e.mailer.Sent, err)
	}
	// A reset link from before (or made any other way) sets no password either.
	if err := e.repos.ReplaceReset(ctx, accounts.PasswordReset{TokenHash: accounts.HashToken("old"), UserID: me.ID,
		CreatedAt: e.clock.Now(), ExpiresAt: e.clock.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.RecoverOptions(ctx, "old")
	is(t, "recover", err, accounts.ErrInvalidReset)
	_, _, err = e.svc.ResetPassword(ctx, "old", "a long new password", "")
	is(t, "reset", err, accounts.ErrInvalidReset)
	if e.get(t, me.ID).PasswordHash != "" {
		t.Error("the reset set a password")
	}
	_ = e.repos.UpdatePassword(ctx, me.ID, "hashed:a long new password")
	_, _, err = e.svc.Login(ctx, "ana@example.com", "a long new password", "")
	is(t, "login", err, accounts.ErrWrongCredentials)
}

// Only a sign-in at the provider holds for an account the provider signs in, or for any account once local login
// is off: a password session from before, or one that raced a link, signs no one in.
func TestAuthenticateNeedsHomeSession(t *testing.T) {
	for _, tc := range []struct {
		name               string
		localOff, provider bool // provider: the account is the home provider's
		amr                string
		want               error
	}{
		{name: "a password session", amr: "pwd"},
		{name: "a provider session", provider: true, amr: "ext"},
		{name: "a password session of an account linked since", provider: true, amr: "pwd", want: accounts.ErrSignedOut},
		{name: "a password session with local login off", localOff: true, amr: "pwd", want: accounts.ErrSignedOut},
		{name: "a provider session with local login off", localOff: true, provider: true, amr: "ext"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHomeEnv(t, tc.localOff, false)
			u, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "a@example.com", PasswordHash: "x"}})
			if err != nil {
				t.Fatal(err)
			}
			if tc.provider {
				if _, err := e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: u.ID, Issuer: homeIssuer, Subject: "sub-a"}); err != nil {
					t.Fatal(err)
				}
			}
			e.putSession(t, u.ID, "tok", e.clock.Now(), false, tc.amr)
			if _, _, err := e.svc.Authenticate(ctx, "tok"); !errors.Is(err, tc.want) {
				t.Errorf("authenticate = %v, want %v", err, tc.want)
			}
		})
	}
	e := newHomeEnv(t, false, false)
	e.putSession(t, e.admin(t).ID, "tok", e.clock.Now(), false, "pwd")
	e.repos.Fail["ListIdentities"] = true
	_, _, err := e.svc.Authenticate(ctx, "tok")
	is(t, "storage", err, errStorage)
}

// The provider's admin is the session's, not only the account's: a session the provider didn't say admin in is a
// member's. An account made here is admin by its own groups.
func TestAuthenticateHomeAdmin(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		provider             bool
		userAdmin, sessAdmin bool
		want                 bool
	}{
		{name: "local admin", userAdmin: true, want: true},
		{name: "local member", sessAdmin: true},
		{name: "provider admin, admin session", provider: true, userAdmin: true, sessAdmin: true, want: true},
		{name: "provider admin, member session", provider: true, userAdmin: true},
		{name: "provider member, admin session", provider: true, sessAdmin: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHomeEnv(t, false, false)
			var groups []string
			if tc.userAdmin {
				groups = []string{accounts.GroupAdmin}
			}
			u, _ := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "a@example.com", Groups: groups}})
			amr := "pwd"
			if tc.provider {
				amr = "ext"
				_, _ = e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: u.ID, Issuer: homeIssuer, Subject: "s"})
			}
			e.putSession(t, u.ID, "tok", e.clock.Now(), tc.sessAdmin, amr)
			me, _ := e.session(t, "tok")
			if me.IsAdmin() != tc.want {
				t.Errorf("admin = %v; want %v", me.IsAdmin(), tc.want)
			}
			if e.get(t, u.ID).IsAdmin() != tc.userAdmin {
				t.Error("the stored account changed")
			}
		})
	}
}

// An account made with the email while the first sign-in was under way keeps it.
func TestSignInHomeEmailTakenMeanwhile(t *testing.T) {
	e := newHomeEnv(t, false, false)
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if _, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "ana@example.com"}}); err != nil {
			t.Fatal(err)
		}
	})
	_, _, err := e.svc.SignInHome(ctx, ana)
	is(t, "email taken meanwhile", err, accounts.ErrHomeEmailTaken)
	e.repos.Fail["GetUserByEmail"] = true
	_, _, err = e.svc.SignInHome(ctx, accounts.Identity{Subject: "s", Email: "bo@example.com"})
	is(t, "storage", err, errStorage)
	// Whether the account with the email is the provider's can't be read: nothing is made.
	e.repos.Fail["GetUserByEmail"], e.repos.Fail["ListIdentities"] = false, true
	_, _, err = e.svc.SignInHome(ctx, accounts.Identity{Subject: "s", Email: "ana@example.com"})
	is(t, "storage", err, errStorage)
	if e.identityOf("s") != "" {
		t.Error("linked")
	}
}

// The home provider's entry points are the app's wiring: without Options.Home they panic, and a link by passkey
// needs passkeys.
func TestHomeOptions(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	defer func() {
		if recover() == nil {
			t.Error("a home sign-in without Options.Home didn't panic")
		}
	}()
	e2 := newHomeEnv(t, false, false)
	e2.svc.SetOptions(func(o *accounts.Options[user]) { o.Passkeys = nil })
	_, err := e2.svc.LinkHomeOptions()
	is(t, "passkeys off", err, accounts.ErrPasskeysOff)
	_, _, _ = e.svc.SignInHome(ctx, ana)
}
