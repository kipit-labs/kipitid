package accounts_test

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// failing runs do with each method of the store failing in turn: the failure comes out as it is.
func (e *homeEnv) failing(t *testing.T, what string, do func() error, methods ...string) {
	t.Helper()
	for _, m := range methods {
		e.repos.Fail[m] = true
		is(t, what+" with "+m+" failing", do(), errStorage)
		e.repos.Fail[m] = false
	}
}

// With the store failing before the link is used, whoever holds it can try again.
func TestLeftLinksSurviveFailures(t *testing.T) {
	e, me, anaUser, eve := left(t, false)
	e.failing(t, "the people", func() error { _, err := e.svc.Users(ctx, me); return err }, "ListUsers", "ListIdentities")
	link := func() error { _, _, err := e.svc.PasswordLink(ctx, me, anaUser.ID); return err }
	e.failing(t, "a link", link, "GetUser", "ReplaceReset")

	l, _, err := e.svc.PasswordLink(ctx, me, anaUser.ID)
	if err != nil {
		t.Fatal(err)
	}
	reset := func() error { _, _, err := e.svc.ResetPassword(ctx, tokenOf(t, l), pw, ""); return err }
	e.failing(t, "a reset", reset, "FindReset", "GetUser", "ConsumeReset")
	e.failing(t, "a ban", func() error { return e.svc.Ban(ctx, me, anaUser.ID, "spam") }, "SetBan")
	e.failing(t, "lifting it", func() error { return e.svc.Unban(ctx, me, anaUser.ID) }, "SetBan")
	e.failing(t, "a group", func() error { return e.svc.SetGroup(ctx, me, anaUser.ID, accounts.GroupAdmin, true) }, "SetGroup")
	if err := reset(); err != nil {
		t.Fatalf("a reset after the failures: %v", err)
	}

	if l, _, err = e.svc.PasswordLink(ctx, me, eve.ID); err != nil {
		t.Fatal(err)
	}
	st, err := e.svc.RecoverOptions(ctx, tokenOf(t, l))
	if err != nil {
		t.Fatal(err)
	}
	e.failing(t, "a passkey's options", func() error { _, err := e.svc.RecoverOptions(ctx, tokenOf(t, l)); return err },
		"FindReset", "GetUser")
	addPasskey := func() error {
		_, _, _, err := e.svc.RecoverWithPasskey(ctx, tokenOf(t, l), "", "eve@example.com", st.ID, "Phone", accountstest.Answer(st.Options, "k-eve", eve.ID))
		return err
	}
	e.failing(t, "a passkey", addPasskey, "ConsumeReset")
	if st, err = e.svc.RecoverOptions(ctx, tokenOf(t, l)); err != nil {
		t.Fatal(err)
	}
	if err := addPasskey(); err != nil {
		t.Fatalf("a passkey after the failures: %v", err)
	}
	if u := e.get(t, eve.ID); u.Email != "eve@example.com" {
		t.Errorf("eve = %+v", u)
	}
}

// A return whose store fails makes no one a second account: the next sign-in finds the kept one.
func TestReturnToKipitidFailures(t *testing.T) {
	e, _, anaUser, _ := left(t, false)
	if err := e.repos.UpdatePassword(ctx, anaUser.ID, "hashed:"+pw); err != nil {
		t.Fatal(err)
	}
	e.start(t, true)
	e.failing(t, "a sign-in", func() error { _, _, err := e.svc.SignInHome(ctx, ana); return err },
		"GetIdentity", "ListIdentities", "GetUser")
	e.failing(t, "a link", func() error { _, _, err := e.svc.LinkHome(ctx, ana, pw, ""); return err }, "GetIdentity", "GetUser", "HandOver")
	if u, _, err := e.svc.LinkHome(ctx, ana, pw, ""); err != nil || u.ID != anaUser.ID {
		t.Fatalf("ana links %+v, %v", u, err)
	}
}

// An app that left while someone was linking takes no link: their password and sessions stay.
func TestLeftWhileLinking(t *testing.T) {
	e, me, token := newLinkEnv(t, false, true, false)
	e.k.Sync(homeIssuer, "sub-eve", "Eve")
	if err := e.k.Leave(ctx, homeIssuer, me.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
	is(t, "a link once the app left", err, accounts.ErrProviderUnavailable)
	if e.identityOf(bo.Subject) != "" {
		t.Error("linked all the same")
	}
	if _, _, err := e.svc.Authenticate(ctx, token); err != nil {
		t.Errorf("signed out: %v", err)
	}
}
