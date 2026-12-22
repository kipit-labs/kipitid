package accounts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// start is the app started again on its store: connected to kipitid, or without it.
func (e *homeEnv) start(t *testing.T, connected bool) {
	t.Helper()
	e.svc.SetOptions(func(o *accounts.Options[user]) {
		o.Home, o.Kipitid, o.LocalOff = nil, nil, false
		o.Providers = nil // an app has none but its home provider
		if connected {
			o.Home, o.Kipitid, o.LocalOff = &e.home, e.k, true
		}
	})
	if err := e.svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
}

// left is an app kipitid was the only way into, that left it: the boss, named, is in with a password of theirs; ana had
// signed in, eve never had. mail is whether it sends email.
func left(t *testing.T, mail bool) (e *homeEnv, bossUser, anaUser, eve user) {
	t.Helper()
	e = newHomeEnv(t, true, true)
	eve = e.k.Sync(homeIssuer, "sub-eve", "Eve")
	id := boss
	id.Admin, id.MFA = true, true
	bossUser, _, bossToken := e.signIn(t, id)
	anaUser, _, _ = e.signIn(t, ana)
	link, err := e.svc.LeaveKipitid(ctx, " "+bossUser.Email)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.Authenticate(ctx, bossToken)
	is(t, "a session from kipitid", err, accounts.ErrSignedOut)
	_, _, err = e.svc.SignInHome(ctx, ana)
	is(t, "kipitid's sign-in, the server still running", err, accounts.ErrProviderUnavailable)

	e.start(t, false)
	if !mail {
		e.svc.SetOptions(func(o *accounts.Options[user]) { o.Mailer = nil })
	}
	u, token, err := e.svc.ResetPassword(ctx, tokenOf(t, link), pw, "")
	if err != nil || u.ID != bossUser.ID || !u.IsAdmin() {
		t.Fatalf("the admin back in: %+v, %v", u, err)
	}
	if bossUser, _ = e.session(t, token); !bossUser.IsAdmin() {
		t.Fatal("the admin's session isn't admin")
	}
	return e, bossUser, anaUser, eve
}

func TestLeaveKipitid(t *testing.T) {
	e, me, anaUser, eve := left(t, false)
	if !hasKind(e.repos.Events(), accounts.AuditLeftKipitid, "kipitid") {
		t.Errorf("audit %v", e.repos.Kinds())
	}
	pending := func(want ...string) {
		t.Helper()
		us, err := e.svc.Users(ctx, me)
		var got []string
		for _, u := range us {
			if u.Pending {
				got = append(got, u.ID)
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if err != nil || len(us) != 3 || !slices.Equal(got, want) {
			t.Fatalf("pending %v of %d, %v, want %v", got, len(us), err, want)
		}
	}
	pending(anaUser.ID, eve.ID)
	link := func(id string) string {
		t.Helper()
		l, emailed, err := e.svc.PasswordLink(ctx, me, id)
		if err != nil || emailed {
			t.Fatalf("link: emailed %v, %v", emailed, err)
		}
		if asks := strings.HasSuffix(l, "&email=1"); asks != (id == eve.ID) {
			t.Errorf("link %q asks for an email: %v", l, asks)
		}
		return tokenOf(t, l)
	}
	if u, _, err := e.svc.ResetPassword(ctx, link(anaUser.ID), pw, "ignored@example.com"); err != nil || u.ID != anaUser.ID || u.Email != "ana@example.com" {
		t.Fatalf("ana back in: %+v, %v", u, err)
	}

	// Eve gives her email with the link, which a refused one leaves.
	token := link(eve.ID)
	if ev := e.lastEvent(); ev.Kind != accounts.AuditPasswordLink || ev.Detail != "Eve" {
		t.Errorf("audit %+v", ev)
	}
	for email, want := range map[string]error{"": accounts.ErrEmailRequired, "nope": accounts.ErrInvalidEmail, "ana@example.com": accounts.ErrEmailTaken} {
		_, _, err := e.svc.ResetPassword(ctx, token, pw, email)
		is(t, "eve with "+email, err, want)
	}
	e.repos.Fail["JoinUser"] = true
	_, _, err := e.svc.ResetPassword(ctx, token, pw, "eve@example.com")
	is(t, "the store down", err, errStorage)
	e.repos.Fail["JoinUser"] = false
	u, _, err := e.svc.ResetPassword(ctx, token, pw, "Eve@example.com")
	if err != nil || u.ID != eve.ID || u.Email != "eve@example.com" || u.EmailVerifiedAt != nil {
		t.Fatalf("eve in: %+v, %v", u, err)
	}
	if _, _, err := e.svc.Login(ctx, "eve@example.com", pw, ""); err != nil {
		t.Error(err)
	}
	pending()
}

// The step's link lost once kipitid's settings are gone: the recovery command gives the admin another.
func TestLeaveKipitidLinkLost(t *testing.T) {
	e, me, _, _ := left(t, false)
	link, err := e.svc.CommandRecoveryLink(ctx, me.Email)
	if err != nil {
		t.Fatal(err)
	}
	if u, _, err := e.svc.ResetPassword(ctx, tokenOf(t, link), "another horse", ""); err != nil || u.ID != me.ID || !u.IsAdmin() {
		t.Errorf("the admin back in: %+v, %v", u, err)
	}
}

// A server sending email mails the links, except to who has no address yet: the admin hands that one out.
func TestLeaveKipitidWithMail(t *testing.T) {
	e, me, anaUser, eve := left(t, true)
	if l, emailed, err := e.svc.PasswordLink(ctx, me, anaUser.ID); err != nil || !emailed || l != "" {
		t.Errorf("ana's link %q, emailed %v, %v", l, emailed, err)
	}
	if l, emailed, err := e.svc.PasswordLink(ctx, me, eve.ID); err != nil || emailed || l == "" {
		t.Errorf("eve's link %q, emailed %v, %v", l, emailed, err)
	}
}

// The link adds a passkey instead: the page asks for the email first.
func TestLeaveKipitidWithPasskey(t *testing.T) {
	e, me, anaUser, eve := left(t, false)
	for _, c := range []struct {
		u     user
		email string
		asked bool
	}{{anaUser, "", false}, {eve, "eve@example.com", true}} {
		l, _, err := e.svc.PasswordLink(ctx, me, c.u.ID)
		if err != nil {
			t.Fatal(err)
		}
		st, err := e.svc.RecoverOptions(ctx, tokenOf(t, l))
		if err != nil || st.Email != c.asked {
			t.Fatalf("%s: options ask for an email: %v, %v", c.u.Name, st.Email, err)
		}
		addPasskey := func(st accounts.RecoveryStart, email string) error {
			_, _, _, err := e.svc.RecoverWithPasskey(ctx, tokenOf(t, l), "", email, st.ID, "Phone", accountstest.Answer(st.Options, "k-"+c.u.ID, c.u.ID))
			return err
		}
		if c.asked {
			is(t, "no email", addPasskey(st, ""), accounts.ErrEmailRequired)
			if st, err = e.svc.RecoverOptions(ctx, tokenOf(t, l)); err != nil {
				t.Fatal(err)
			}
		}
		if err := addPasskey(st, c.email); err != nil {
			t.Fatalf("%s: %v", c.u.Name, err)
		}
	}
	if got := e.get(t, eve.ID); got.Email != "eve@example.com" {
		t.Errorf("eve = %+v", got)
	}
}

// Back on kipitid, no one gets a second account: who set nothing here signs in as before, who did links with it, even
// after changing their email here.
func TestReturnToKipitid(t *testing.T) {
	e, me, anaUser, eve := left(t, false)
	l, _, err := e.svc.PasswordLink(ctx, me, anaUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := e.svc.ResetPassword(ctx, tokenOf(t, l), pw, "")
	if err != nil {
		t.Fatal(err)
	}
	a, sess := e.session(t, token)
	if ids, err := e.svc.Identities(ctx, a); err != nil || len(ids.Identities) != 0 {
		t.Errorf("the link kept shows as a way in: %+v, %v", ids, err)
	}
	if _, _, err := e.svc.ChangeEmail(ctx, a, sess, "ana@new.example", pw); err != nil {
		t.Fatal(err)
	}

	e.start(t, true)
	e.k.Sync(homeIssuer, ana.Subject, "Ana")
	e.k.Sync(homeIssuer, "sub-eve", "Eve")
	if u, _, _ := e.signIn(t, accounts.Identity{Subject: "sub-eve", Email: "eve@example.com"}); u.ID != eve.ID {
		t.Errorf("eve signs in as %+v", u)
	}
	_, _, err = e.svc.SignInHome(ctx, ana)
	is(t, "ana, with a password here", err, accounts.ErrLinkRequired)
	_, _, err = e.svc.LinkHome(ctx, ana, "wrong password", "")
	is(t, "with a wrong password", err, accounts.ErrWrongCredentials)
	if u, _, err := e.svc.LinkHome(ctx, ana, pw, ""); err != nil || u.ID != anaUser.ID {
		t.Fatalf("ana links %+v, %v", u, err)
	}
	if u, _, _ := e.signIn(t, ana); u.ID != anaUser.ID || u.Email != "ana@example.com" {
		t.Errorf("ana signs in as %+v", u)
	}
	us, err := e.repos.ListUsers(ctx)
	if err != nil || len(us) != 3 {
		t.Errorf("%d accounts, %v, want 3", len(us), err)
	}
}

// A kept subject whose account another person linked since goes by the email, as anyone new.
func TestReturnToKipitidLinkedElsewhere(t *testing.T) {
	e, _, anaUser, _ := left(t, false)
	if err := e.repos.UpdatePassword(ctx, anaUser.ID, "hashed:"+pw); err != nil {
		t.Fatal(err)
	}
	e.start(t, true)
	if _, err := e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: anaUser.ID, Issuer: homeIssuer, Subject: "sub-other"}); err != nil {
		t.Fatal(err)
	}
	moved := ana
	moved.Email = "ana@new.example"
	if u, _, _ := e.signIn(t, moved); u.ID == anaUser.ID {
		t.Error("signed in to an account someone else linked")
	}
}

func TestLeaveKipitidRefusals(t *testing.T) {
	off := newEnv(t, false, accounts.Options[user]{})
	if _, err := off.svc.LeaveKipitid(ctx, "a@b.c"); err == nil {
		t.Error("left without a home provider")
	}
	e := newHomeEnv(t, true, true)
	u, _, token := e.signIn(t, ana)
	_, err := e.svc.LeaveKipitid(ctx, "nope")
	is(t, "not an email", err, accounts.ErrInvalidEmail)
	_, err = e.svc.LeaveKipitid(ctx, "nobody@example.com")
	is(t, "nobody", err, accounts.ErrNotFound)
	e.k.Ban(u.ID, true)
	_, err = e.svc.LeaveKipitid(ctx, u.Email)
	is(t, "banned at kipitid", err, accounts.ErrBannedUser)
	e.k.Ban(u.ID, false)
	for _, method := range []string{"Leave", "ListIdentities"} {
		e.repos.Fail[method] = true
		_, err = e.svc.LeaveKipitid(ctx, u.Email)
		is(t, method, err, errStorage)
		e.repos.Fail[method] = false
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("a refused leave signed someone out: %v", err)
	}
	// The link fails after the step: running it again gives one.
	e.repos.Fail["ReplaceReset"] = true
	_, err = e.svc.LeaveKipitid(ctx, u.Email)
	is(t, "no link", err, errStorage)
	e.repos.Fail["ReplaceReset"] = false
	if link, err := e.svc.LeaveKipitid(ctx, u.Email); err != nil || link == "" {
		t.Errorf("run again: %q, %v", link, err)
	}
	for _, method := range []string{"Left", "Rejoin"} {
		e.repos.Fail[method] = true
		is(t, "started with "+method+" failing", e.svc.InitAuth(ctx), errStorage)
		e.repos.Fail[method] = false
	}
	e.repos.Fail["Left"] = true
	_, _, err = e.svc.SignInHome(ctx, ana)
	is(t, "a sign-in with Left failing", err, errStorage)
}
