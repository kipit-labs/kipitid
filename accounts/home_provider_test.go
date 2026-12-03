package accounts_test

import (
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// An account the home provider signs in has its password there: it sets none here, and with local login off nobody
// does. Someone who made it at kipitid with another person's email could otherwise give it a password, unlink
// kipitid and keep it out of kipitid's bans.
func TestHomeAccountSetsNoPassword(t *testing.T) {
	for _, localOff := range []bool{false, true} {
		e := newHomeEnv(t, localOff, false)
		me, sess, _ := e.signIn(t, withAuthTime(ana, e.clock.Now()))
		want := accounts.ErrAtProvider
		if localOff {
			want = accounts.ErrLocalLoginOff
		}
		is(t, "change password", e.svc.ChangePassword(ctx, me, sess, "", "a long new password"), want)
		if e.get(t, me.ID).PasswordHash != "" {
			t.Errorf("local off %v: a password set", localOff)
		}
	}
	// With local login off, an account made here before keeps the password it had: none is set.
	e, me, token := newLinkEnv(t, false, false, false)
	_, sess := e.session(t, token)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.LocalOff = true })
	hash := e.get(t, me.ID).PasswordHash
	is(t, "an account made here", e.svc.ChangePassword(ctx, me, sess, pw, "a long new password"), accounts.ErrLocalLoginOff)
	if e.get(t, me.ID).PasswordHash != hash {
		t.Error("the password changed")
	}
}

// An account the home provider signs in proves it's the person by signing in there again, within ReauthWindow:
// neither a password it got some other way nor a second factor passed lately stands in for it.
func TestHomeAccountConfirmsAtProvider(t *testing.T) {
	for _, tc := range []struct {
		name string
		// passed is how a change is attempted an hour after the sign-in at the provider.
		passed func(e *homeEnv, me user, token string) (user, accounts.Session, string)
	}{
		{name: "a password", passed: func(e *homeEnv, me user, token string) (user, accounts.Session, string) {
			_ = e.repos.UpdatePassword(ctx, me.ID, "hashed:"+pw)
			e.clock.Advance(time.Hour)
			me, sess := e.session(t, token)
			return me, sess, pw
		}},
		{name: "a second factor passed lately", passed: func(e *homeEnv, me user, token string) (user, accounts.Session, string) {
			secret := e.enrolledBefore(t, me.ID)
			e.clock.Advance(time.Hour)
			me, sess := e.session(t, token)
			err := e.svc.StepUp(ctx, me, sess, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
			is(t, "step up here", err, accounts.ErrReauthRequired)
			_ = e.repos.SetSessionMFA(ctx, sess.TokenHash, []string{"ext", "otp", "mfa"}, e.clock.Now()) // as before it was refused
			me, sess = e.session(t, token)
			return me, sess, ""
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHomeEnv(t, false, false)
			me, _, token := e.signIn(t, withAuthTime(ana, e.clock.Now()))
			me, sess, password := tc.passed(e, me, token)
			is(t, "delete", e.svc.DeleteMe(ctx, me, sess, password), accounts.ErrReauthRequired)
			is(t, "change factors", e.svc.ChangeFactors(ctx, me, sess, &password), accounts.ErrReauthRequired)
			if _, err := e.repos.GetUser(ctx, me.ID); err != nil {
				t.Errorf("deleted: %v", err)
			}
		})
	}
}

// The home provider's identity is how its account signs in, for good: it is never unlinked, password or not.
func TestUnlinkHome(t *testing.T) {
	e := newHomeEnv(t, false, false)
	me, sess, _ := e.signIn(t, withAuthTime(ana, e.clock.Now()))
	_ = e.repos.UpdatePassword(ctx, me.ID, "hashed:"+pw)
	me = e.get(t, me.ID)
	ids, err := e.svc.Identities(ctx, me)
	if err != nil || len(ids.Identities) != 1 {
		t.Fatalf("identities = %+v, %v", ids, err)
	}
	is(t, "unlink", e.svc.Unlink(ctx, me, sess, ids.Identities[0].ID, pw), accounts.ErrAtProvider)
	e.repos.Fail["ListIdentities"] = true
	is(t, "unlink, the identities unreadable", e.svc.Unlink(ctx, me, sess, ids.Identities[0].ID, pw), errStorage)
	e.repos.Fail["ListIdentities"] = false
	if e.identityOf(ana.Subject) != me.ID {
		t.Error("unlinked")
	}
}

// The groups of an account the home provider signs in are the provider's: no admin here makes it admin or takes it
// away. A person kipitid's sync made who never signed in has no account here to make admin (kipitfit's
// TestMakeAdminRefusesPerson).
func TestSetGroupAtHome(t *testing.T) {
	e := newHomeEnv(t, false, true)
	admin := ana
	admin.Admin = true
	me, _, _ := e.signIn(t, admin)
	bo, _, _ := e.signIn(t, accounts.Identity{Subject: "sub-bo", Email: "bo@example.com"})
	for _, member := range []bool{true, false} {
		is(t, "an account the provider signs in", e.svc.SetGroup(ctx, me, bo.ID, accounts.GroupAdmin, member), accounts.ErrAtProvider)
	}
	if e.get(t, bo.ID).IsAdmin() {
		t.Error("made admin")
	}
	cy := e.k.Sync(homeIssuer, "sub-cy", "Cy")
	is(t, "a person", e.svc.SetGroup(ctx, me, cy.ID, accounts.GroupAdmin, true), accounts.ErrNotFound)
	if e.get(t, cy.ID).IsAdmin() {
		t.Error("the person is admin")
	}
}

// Passwords off, no password links an account: its passkey does.
func TestLinkHomePasswordsOff(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, false, false)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.PasswordsOff = true })
	_, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, e.clock.Now()), pw, "")
	is(t, "link", err, accounts.ErrPasswordsOff)
	if e.identityOf(bo.Subject) == me.ID || e.get(t, me.ID).PasswordHash == "" {
		t.Error("linked")
	}
}
