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

// The app's own setting says whether a home admin needs one: with AdminMFAOptional one the provider asked none of is
// admin, and one it asked still comes back once it is past the window.
func TestHomeAdminMFAOptional(t *testing.T) {
	e := newHomeEnv(t, true, false)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.AdminMFAOptional = true })
	id := boss
	id.AuthTime = e.clock.Now()
	_, _, token := e.signIn(t, id)
	u, sess := e.session(t, token)
	is(t, "none at the provider", e.svc.AdminAccess(u, sess), nil)
	id.MFA = true
	_, _, token = e.signIn(t, id)
	e.clock.Advance(accounts.AdminMFAWindow)
	u, sess = e.session(t, token)
	is(t, "one there, past the window", e.svc.AdminAccess(u, sess), accounts.ErrReauthRequired)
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

// What an admin here may do to an account the home provider signs in: keep it out of this app, sign it out of it,
// remove it from it. How it signs in and its admin are the provider's, a password it has here besides or not; after
// leaving kipitid, all of it is the app's.
func TestAdminOnHomeAccount(t *testing.T) {
	for _, password := range []bool{false, true} {
		e := newHomeEnv(t, false, true)
		admin := e.admin(t)
		u, _, _ := e.signIn(t, ana)
		if password {
			if err := e.repos.UpdatePassword(ctx, u.ID, "hashed:"+pw); err != nil {
				t.Fatal(err)
			}
		}
		theirs := map[string]func() error{
			"password link":    func() error { _, _, err := e.svc.PasswordLink(ctx, admin, u.ID); return err },
			"recovery link":    func() error { return e.svc.RecoveryLink(ctx, admin, u.ID) },
			"recovery command": func() error { _, err := e.svc.CommandRecoveryLink(ctx, u.Email); return err },
			"make admin":       func() error { return e.svc.SetGroup(ctx, admin, u.ID, accounts.GroupAdmin, true) },
			"remove admin":     func() error { return e.svc.SetGroup(ctx, admin, u.ID, accounts.GroupAdmin, false) },
		}
		for what, do := range theirs {
			is(t, what, do(), accounts.ErrAtProvider)
		}
		if n := len(e.mailer.Sent); n != 0 {
			t.Errorf("%d emails sent for links that can't work", n)
		}
		if n := e.sessionsOf(t, u.ID); n != 1 {
			t.Errorf("%d sessions after the refusals, want 1", n)
		}
		is(t, "sign out", e.svc.RevokeUserSessions(ctx, admin, u.ID), nil)
		is(t, "ban", e.svc.Ban(ctx, admin, u.ID, "spam"), nil)
		_, _, err := e.svc.SignInHome(ctx, ana)
		if !errors.Is(err, accounts.ErrBanned) {
			t.Errorf("a sign-in while banned here: %v", err)
		}
		is(t, "lifting it", e.svc.Unban(ctx, admin, u.ID), nil)

		if _, err := e.svc.LeaveKipitid(ctx, admin.Email); err != nil {
			t.Fatal(err)
		}
		e.start(t, false)
		for _, what := range []string{"password link", "recovery link", "recovery command", "make admin", "remove admin"} {
			is(t, what+" after leaving", theirs[what](), nil)
		}
		is(t, "removal", e.svc.DeleteUser(ctx, admin, u.ID), nil)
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

// Kipitid's ban is told to an admin apart from the app's own, which is lifted alone, and to nobody else; once the app
// left kipitid it is the app's.
func TestUsersBannedAtProvider(t *testing.T) {
	e := newHomeEnv(t, false, true)
	admin := e.admin(t)
	home, _, _ := e.signIn(t, accounts.Identity{Subject: "s-ana", Email: "ana@example.com", Name: "Ana"})
	e.k.Ban(home.ID, true)
	check := func(what string, atProvider, here bool) {
		t.Helper()
		us, err := e.svc.Users(ctx, admin)
		if err != nil || len(us) != 2 {
			t.Fatalf("%s: users = %+v, %v", what, us, err)
		}
		for _, u := range us {
			if is := u.ID == home.ID; u.BannedAtProvider != (is && atProvider) || (u.BannedAt != nil) != (is && here) {
				t.Errorf("%s: %s banned at the provider = %v, here = %v", what, u.Name, u.BannedAtProvider, u.BannedAt)
			}
		}
	}
	check("banned at kipitid", true, false)
	is(t, "Ban", e.svc.Ban(ctx, admin, home.ID, "spam"), nil)
	check("banned at both", true, true)
	is(t, "Unban", e.svc.Unban(ctx, admin, home.ID), nil)
	check("the app's ban lifted", true, false)
	_, err := e.svc.Users(ctx, home)
	is(t, "a member", err, accounts.ErrNotAdmin)
	if u, err := e.repos.GetUser(ctx, home.ID); err != nil || u.BannedAtProvider {
		t.Errorf("outside the admin's list = %+v, %v", u, err)
	}
	e.k.Ban(home.ID, false)
	check("kipitid's ban lifted", false, false)

	e.k.Ban(home.ID, true)
	if _, err := e.svc.LeaveKipitid(ctx, admin.Email); err != nil {
		t.Fatal(err)
	}
	check("after leaving", false, true)
}
