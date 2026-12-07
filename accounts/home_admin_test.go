package accounts_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

var boss = accounts.Identity{Subject: "sub-boss", Email: "boss@example.com", Name: "Boss", Admin: true}

// A home admin is admin through the provider's second factor: a sign-in whose amr says one passed there, within
// AdminMFAWindow of when it did (auth_time); past it, a sign-in there again; without one, never.
func TestHomeAdminThroughProviderMFA(t *testing.T) {
	for name, c := range map[string]struct {
		mfa  bool
		ago  time.Duration // auth_time before now; -1 for none said
		want error
	}{
		"second factor":       {true, 0, nil},
		"a while ago":         {true, time.Minute, nil},
		"none":                {false, 0, accounts.ErrProviderMFARequired},
		"past the window":     {true, accounts.AdminMFAWindow, accounts.ErrReauthRequired},
		"no auth_time":        {true, -1, accounts.ErrReauthRequired},
		"not admin there now": {true, 0, accounts.ErrNotAdmin},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHomeEnv(t, true, false)
			id := boss
			id.MFA = c.mfa
			if c.ago >= 0 {
				id.AuthTime = e.clock.Now().Add(-c.ago)
			}
			id.Admin = name != "not admin there now"
			_, _, token := e.signIn(t, id)
			u, sess := e.session(t, token)
			is(t, "admin access", e.svc.AdminAccess(u, sess), c.want)
		})
	}
	e := newHomeEnv(t, true, false)
	id := boss
	id.MFA, id.AuthTime = true, e.clock.Now()
	_, _, token := e.signIn(t, id)
	e.clock.Advance(accounts.AdminMFAWindow)
	u, sess := e.session(t, token)
	is(t, "window over", e.svc.AdminAccess(u, sess), accounts.ErrReauthRequired)
}

// The provider's word on a second factor counts for the home provider alone: an app's own way in still can't claim a second factor.
func TestOnlyHomeSignInTakesMFA(t *testing.T) {
	e := newHomeEnv(t, true, false)
	id := boss
	id.AuthTime = e.clock.Now()
	u, _, _ := e.signIn(t, id)
	_, err := e.svc.NewSession(ctx, u.ID, []string{"ext", "mfa"}, e.clock.Now())
	is(t, "own way in", err, accounts.ErrMFAClaimed)
}

// An account the home provider signs in has its second factors there: it adds none here, so a stolen session fresh
// from the provider can't add one of its own, and can't pass one here to act as admin.
func TestHomeAccountAddsNoFactor(t *testing.T) {
	e := newHomeEnv(t, false, false)
	id := boss
	id.AuthTime = e.clock.Now()
	_, _, token := e.signIn(t, id)
	u, sess := e.session(t, token)
	_, err := e.svc.BeginTOTP(ctx, u, sess, "")
	is(t, "begin TOTP", err, accounts.ErrAtProvider)
	_, err = e.svc.EnableTOTP(ctx, u, sess, "000000")
	is(t, "enable TOTP", err, accounts.ErrAtProvider)
	_, err = e.svc.PasskeyOptions(ctx, u, sess, "")
	is(t, "passkey options", err, accounts.ErrAtProvider)
	_, err = e.svc.AddPasskey(ctx, u, sess, "c", "Key", nil)
	is(t, "add passkey", err, accounts.ErrAtProvider)
	is(t, "step up", e.svc.StepUp(ctx, u, sess, accounts.Proof{Code: "000000"}), accounts.ErrReauthRequired)
	if got := e.get(t, u.ID); got.MFA || got.TOTPSecret != "" {
		t.Errorf("enrolled: %+v", got)
	}
}

// A local admin handing their account over is admin through the provider's second factor from then on, not the one
// they had here and passed to link.
func TestLinkedAdminThroughProviderMFA(t *testing.T) {
	for name, c := range map[string]struct {
		mfa  bool
		want error
	}{
		"provider's second factor": {true, nil},
		"none at the provider":     {false, accounts.ErrProviderMFARequired},
	} {
		t.Run(name, func(t *testing.T) {
			e := newHomeEnv(t, false, false)
			admin := e.admin(t)
			_, token, err := e.svc.Login(ctx, admin.Email, pw, "")
			if err != nil {
				t.Fatal(err)
			}
			secret, _, _ := e.enroll(t, token)
			e.clock.Advance(30 * time.Second)
			id := accounts.Identity{Subject: "sub-admin", Email: admin.Email, Admin: true, MFA: c.mfa, AuthTime: e.clock.Now()}
			_, _, err = e.svc.LinkHome(ctx, id, pw, "")
			var step *accounts.SecondStep
			if !errors.As(err, &step) {
				t.Fatalf("link = %v", err)
			}
			_, linked, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
			if err != nil {
				t.Fatal(err)
			}
			u, sess := e.session(t, linked)
			is(t, "admin access", e.svc.AdminAccess(u, sess), c.want)
			_, err = e.svc.BeginTOTP(ctx, u, sess, "")
			is(t, "a factor here again", err, accounts.ErrAtProvider)
		})
	}
}

// The people's list says whose second factor is the home provider's, so an admin who has one there isn't shown
// without.
func TestUsersAtProvider(t *testing.T) {
	e := newHomeEnv(t, false, false)
	admin := e.admin(t)
	home, _, _ := e.signIn(t, boss)
	us, err := e.svc.Users(ctx, admin)
	if err != nil || len(us) != 2 {
		t.Fatalf("users = %+v, %v", us, err)
	}
	for _, u := range us {
		if want := u.ID == home.ID; u.AtProvider != want {
			t.Errorf("%s at the provider = %v, want %v", u.Name, u.AtProvider, want)
		}
	}
	e.repos.Fail["ListIdentities"] = true
	_, err = e.svc.Users(ctx, admin)
	is(t, "storage down", err, errStorage)
}
