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

// The first pass for someone makes their account, or joins the person the sync made; the next ones find it, writing
// nothing, and follow their email. None starts a session, and none is an admin's.
func TestAuthenticatePass(t *testing.T) {
	for _, connected := range []bool{false, true} {
		e := newHomeEnv(t, true, connected)
		if connected {
			e.k.Sync(homeIssuer, ana.Subject, "Ana")
		}
		u, sess, err := e.svc.AuthenticatePass(ctx, e.pass(ana))
		if err != nil || u.Email != "ana@example.com" || u.Name != "Ana" || e.identityOf(ana.Subject) != u.ID {
			t.Fatalf("connected %v: %+v, %v", connected, u, err)
		}
		if sess.ID != "" || sess.UserID != u.ID || sess.SID != "s1" || sess.MFAAt != nil || !sess.CreatedAt.IsZero() || e.sessionsOf(t, u.ID) != 0 {
			t.Errorf("session %+v, %d stored", sess, e.sessionsOf(t, u.ID))
		}
		events := len(e.repos.Events())
		for _, method := range []string{"IdentityUsed", "JoinUser", "CreateExternalUser", "SetEmail"} {
			e.repos.Fail[method] = true
		}
		if again, _, err := e.svc.AuthenticatePass(ctx, e.pass(ana)); err != nil || again.ID != u.ID || len(e.repos.Events()) != events {
			t.Errorf("again: %+v, %v, audit %v", again, err, e.repos.Kinds())
		}
		clear(e.repos.Fail)
		moved := e.pass(ana)
		moved.Email = "ana@new.example"
		if u, _, err := e.svc.AuthenticatePass(ctx, moved); err != nil || u.Email != "ana@new.example" {
			t.Errorf("another email: %+v, %v", u, err)
		}

		admin := ana
		admin.Admin, admin.AuthTime = true, e.clock.Now()
		e.signIn(t, admin)
		if u, sess, err := e.svc.AuthenticatePass(ctx, moved); err != nil || u.IsAdmin() || sess.Admin || e.svc.AdminAccess(u, sess) == nil {
			t.Errorf("an admin's pass: %+v, %+v, %v", u, sess, err)
		}
		if !e.get(t, u.ID).IsAdmin() {
			t.Error("the pass took their admin for good")
		}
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
	refused("an account made here has the email", e.pass(bo), accounts.ErrLinkRequired)
	if e.identityOf(bo.Subject) != "" {
		t.Error("a pass took over an account made here")
	}
	refused("nobody", accounts.Identity{Email: "x@example.com"}, accounts.ErrHomeEmailMissing)
	refused("no email", accounts.Identity{Subject: "sub-x"}, accounts.ErrHomeEmailMissing)
	other := e.pass(ana)
	other.Issuer = "https://other.example"
	refused("another issuer's", other, accounts.ErrHomeEmailMissing)

	// bo's account, handed over with its passkey still there.
	if err := e.k.HandOver(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: bo.Subject}); err != nil {
		t.Fatal(err)
	}
	refused("a second factor of its own", e.pass(bo), accounts.ErrPassSecondFactor)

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

	alone := newEnv(t, false, accounts.Options[user]{})
	_, _, err = alone.svc.AuthenticatePass(ctx, accounts.Identity{Subject: "x"})
	is(t, "no home provider", err, accounts.ErrSignedOut)
}
