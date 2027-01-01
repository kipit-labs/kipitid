package accounts_test

import (
	"context"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// pass is id as a full pass signed now says it: no admin, no ID token.
func (e *homeEnv) pass(id accounts.Identity) accounts.Identity {
	return accounts.Identity{Subject: id.Subject, Email: id.Email, Name: id.Name, SID: "s1", AuthTime: e.clock.Now()}
}

// The first pass for someone the sync made joins them; the next ones write nothing, but to follow their email. None starts
// a session, and none is an admin's.
func TestAuthenticatePass(t *testing.T) {
	e := newHomeEnv(t, true, true)
	person := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	u, sess, err := e.svc.AuthenticatePass(ctx, e.pass(ana))
	if err != nil || u.ID != person.ID || u.Email != "ana@example.com" || u.Name != "Ana" {
		t.Fatalf("%+v, %v", u, err)
	}
	if sess.ID != "" || sess.UserID != u.ID || sess.SID != "s1" || sess.MFAAt != nil || !sess.CreatedAt.IsZero() || e.sessionsOf(t, u.ID) != 0 {
		t.Errorf("session %+v, %d stored", sess, e.sessionsOf(t, u.ID))
	}
	e.clock.Advance(time.Minute)
	events := len(e.repos.Events())
	writes := []string{"IdentityUsed", "JoinUser", "CreateExternalUser", "SetEmail"}
	for _, method := range writes {
		e.repos.Fail[method] = true
	}
	old := e.pass(ana)
	if again, _, err := e.svc.AuthenticatePass(ctx, old); err != nil || again.ID != u.ID || len(e.repos.Events()) != events {
		t.Errorf("again: %+v, %v, audit %v", again, err, e.repos.Kinds())
	}
	for _, method := range writes {
		e.repos.Fail[method] = false
	}
	e.clock.Advance(time.Minute)
	moved := e.pass(ana)
	moved.Email = "ana@new.example"
	if u, _, err := e.svc.AuthenticatePass(ctx, moved); err != nil || u.Email != "ana@new.example" {
		t.Errorf("another email: %+v, %v", u, err)
	}
	if u, _, err := e.svc.AuthenticatePass(ctx, old); err != nil || u.Email != "ana@new.example" {
		t.Errorf("one signed before it: %+v, %v", u, err)
	}

	admin := moved
	admin.Admin, admin.AuthTime = true, e.clock.Now()
	e.signIn(t, admin)
	if u, sess, err := e.svc.AuthenticatePass(ctx, moved); err != nil || u.IsAdmin() || sess.Admin || e.svc.AdminAccess(u, sess) == nil {
		t.Errorf("an admin's pass: %+v, %+v, %v", u, sess, err)
	}
	if !e.get(t, u.ID).IsAdmin() {
		t.Error("the pass took their admin for good")
	}
}

// A page's first requests come together: each finds the one account.
func TestAuthenticatePassAtOnce(t *testing.T) {
	e := newHomeEnv(t, true, true)
	p := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	pass := e.pass(ana)
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() {
			u, _, err := e.svc.AuthenticatePass(ctx, pass)
			if err == nil && u.ID != p.ID {
				err = errStorage
			}
			errs <- err
		}()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}

	// Staged: another request joined them after this one read them, before it looked for the email.
	q := e.k.Sync(homeIssuer, bo.Subject, "Bo")
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if err := e.k.JoinUser(ctx, q.ID, "bo@example.com"); err != nil {
			t.Fatal(err)
		}
	})
	if u, _, err := e.svc.AuthenticatePass(ctx, e.pass(bo)); err != nil || u.ID != q.ID || u.Email != "bo@example.com" {
		t.Errorf("joined meanwhile: %+v, %v", u, err)
	}
}

// Whom a sign-in would refuse, a pass doesn't let in either, and the refusals aren't audited: each request would be.
func TestAuthenticatePassRefused(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, true, true)
	refused := func(what string, id accounts.Identity, want error) {
		t.Helper()
		events := len(e.repos.Events())
		_, _, err := e.svc.AuthenticatePass(ctx, id)
		is(t, what, err, want)
		if len(e.repos.Events()) != events {
			t.Errorf("%s: audited %v", what, e.repos.Kinds())
		}
	}
	admin, err := e.repos.GetUserByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	person := e.k.Sync(homeIssuer, bo.Subject, "Bo")
	refused("an account made here has the email", e.pass(bo), accounts.ErrLinkRequired)
	if e.identityOf(bo.Subject) != person.ID || e.get(t, person.ID).Email != "" {
		t.Error("a pass took over an account made here")
	}
	refused("someone the sync didn't bring", e.pass(ana), accounts.ErrProviderUnavailable)
	if e.identityOf(ana.Subject) != "" {
		t.Error("a pass made someone: one deleted at kipitid would be back")
	}
	refused("nobody", accounts.Identity{Email: "x@example.com"}, accounts.ErrHomeEmailMissing)
	e.k.Sync(homeIssuer, "sub-x", "X")
	refused("no email", accounts.Identity{Subject: "sub-x", AuthTime: e.clock.Now()}, accounts.ErrHomeEmailMissing)
	other := e.pass(ana)
	other.Issuer = "https://other.example"
	refused("another issuer's", other, accounts.ErrHomeEmailMissing)

	// bo's account, handed over with its passkey still there.
	if err := e.k.HandOver(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: bo.Subject}); err != nil {
		t.Fatal(err)
	}
	refused("a second factor of its own", e.pass(bo), accounts.ErrPassSecondFactor)

	e.k.Sync(homeIssuer, ana.Subject, "Ana")
	u, _, err := e.svc.AuthenticatePass(ctx, e.pass(ana))
	if err != nil {
		t.Fatal(err)
	}
	p := e.pass(ana)
	e.clock.Advance(time.Minute)
	e.k.SignOutEverywhere(u.ID, e.clock.Now())
	refused("signed before a sign-out everywhere", p, accounts.ErrSignInRevoked)
	if _, _, err := e.svc.AuthenticatePass(ctx, e.pass(ana)); err != nil {
		t.Errorf("signed after it: %v", err)
	}
	e.k.Owes(u.ID)
	e.k.LinkedErr = errStorage
	refused("owing kipitid a link", e.pass(ana), accounts.ErrProviderUnavailable)
	e.k.LinkedErr = nil
	e.k.Ban(u.ID, true)
	refused("banned at kipitid", e.pass(ana), accounts.ErrBanned)

	if _, _, err := e.svc.AuthenticatePass(context.Background(), e.pass(ana)); err == nil {
		t.Error("a request without its client")
	}
	for _, method := range []string{"GetIdentity", "GetUser"} {
		e.repos.Fail[method] = true
		refused(method, e.pass(ana), errStorage)
		e.repos.Fail[method] = false
	}
	if err := e.k.Leave(ctx, homeIssuer, admin.ID); err != nil {
		t.Fatal(err)
	}
	refused("once the app left kipitid", e.pass(ana), accounts.ErrProviderUnavailable)

	_, _, err = newEnv(t, false, accounts.Options[user]{}).svc.AuthenticatePass(ctx, accounts.Identity{Subject: "x"})
	is(t, "no home provider", err, accounts.ErrSignedOut)
	_, _, err = newHomeEnv(t, true, false).svc.AuthenticatePass(ctx, ana)
	is(t, "a provider that isn't kipitid", err, accounts.ErrSignedOut)
}
