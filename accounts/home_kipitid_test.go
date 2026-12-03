package accounts_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The home provider being kipitid: its sync's people, its bans and sign-outs, and the links owed to it, as kipitfit
// and kipitrek had them (their kipitid_test.go).

// A person the sync made signs in once as themselves: their email joins them, the same account, unless an account
// made here has it, which they link instead, in that person's place.
func TestSignInHomeAsPerson(t *testing.T) {
	e := newHomeEnv(t, false, true)
	p := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	if st, _ := e.svc.State(ctx, ""); !st.SetupRequired {
		t.Error("the people kipitid's sync made closed the setup")
	}
	u, _, _ := e.signIn(t, ana)
	if u.ID != p.ID || u.Email != "ana@example.com" || u.Name != "Ana" {
		t.Fatalf("signed in as %+v", u)
	}
	if !hasKind(e.repos.Events(), accounts.AuditRegistered, "kipitid") {
		t.Errorf("audit %v", e.repos.Kinds())
	}

	e, me, _ := newLinkEnv(t, false, true, false)
	b := e.k.Sync(homeIssuer, bo.Subject, "Bo")
	_, _, err := e.svc.SignInHome(ctx, bo)
	is(t, "an account made here has the email", err, accounts.ErrLinkRequired)
	if e.get(t, b.ID).Email != "" {
		t.Errorf("the person joined: %+v", e.get(t, b.ID))
	}
	u, _, err = e.svc.LinkHome(ctx, bo, pw, "")
	if err != nil || u.ID != me.ID || !slices.Equal(e.k.Paid, []string{me.ID}) || e.identityOf(bo.Subject) != me.ID {
		t.Fatalf("linked %+v, %v, %v", u, err, e.k.Paid)
	}
	if _, err := e.repos.GetUser(ctx, b.ID); !errors.Is(err, accounts.ErrNotFound) {
		t.Error("the person the sync made is still there")
	}
	eve := e.k.Sync(homeIssuer, "sub-eve", "Eve")
	for email, want := range map[string]error{"admin@example.com": accounts.ErrLinkRequired, "bo@example.com": accounts.ErrHomeEmailTaken,
		"nope": accounts.ErrHomeEmailMissing} {
		_, _, err := e.svc.SignInHome(ctx, accounts.Identity{Subject: "sub-eve", Email: email})
		is(t, "eve as "+email, err, want)
	}
	if e.get(t, eve.ID).Email != "" {
		t.Errorf("eve joined: %+v", e.get(t, eve.ID))
	}
}

// A join that finds the email taken, or the person joined, meanwhile.
func TestSignInHomeJoinRace(t *testing.T) {
	e := newHomeEnv(t, false, true)
	p := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	e.repos.Fail["JoinUser"] = true
	_, _, err := e.svc.SignInHome(ctx, ana)
	is(t, "storage", err, errStorage)
	e.repos.Fail["JoinUser"] = false

	// Signed in twice at once: the other sign-in joined them.
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if err := e.k.JoinUser(ctx, p.ID, "ana@example.com"); err != nil {
			t.Fatal(err)
		}
	})
	if u, token, err := e.svc.SignInHome(ctx, ana); err != nil || token == "" || u.ID != p.ID || u.Email != "ana@example.com" {
		t.Errorf("joined meanwhile: %+v, %v", u, err)
	}
	// The email got an account here since the person's sign-in read none: another of the sync's people's.
	q := e.k.Sync(homeIssuer, "sub-q", "Q")
	_, _, err = e.svc.SignInHome(ctx, accounts.Identity{Subject: "sub-q", Email: "ana@example.com"})
	is(t, "the email taken", err, accounts.ErrHomeEmailTaken)
	if e.get(t, q.ID).Email != "" {
		t.Error("q joined")
	}
	// ...or while it joined them.
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if _, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "q@example.com"}}); err != nil {
			t.Fatal(err)
		}
	})
	_, _, err = e.svc.SignInHome(ctx, accounts.Identity{Subject: "sub-q", Email: "q@example.com"})
	is(t, "the email taken while joining", err, accounts.ErrHomeEmailTaken)
	if e.get(t, q.ID).Email != "" {
		t.Error("q joined")
	}
}

// kipitid not taking the account's friendships keeps the link but starts no session, nor makes it admin: the next
// sign-in at the provider finishes the link before any session starts.
func TestLinkFailsAtKipitid(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, true, false)
	e.k.LinkedErr = errors.New("down")
	admin := withAuthTime(bo, e.clock.Now())
	admin.Admin = true
	_, _, err := e.svc.LinkHome(ctx, admin, pw, "")
	is(t, "link", err, accounts.ErrProviderUnavailable)
	got := e.get(t, me.ID)
	if e.identityOf(bo.Subject) != me.ID || got.PasswordHash != "" || !got.LinkOwed || got.IsAdmin() {
		t.Errorf("after the failed link: %+v", got)
	}
	if n := e.sessionsOf(t, me.ID); n != 0 {
		t.Errorf("%d sessions", n)
	}
	_, _, err = e.svc.SignInHome(ctx, admin)
	is(t, "sign-in, kipitid down", err, accounts.ErrProviderUnavailable)
	if e.sessionsOf(t, me.ID) != 0 || e.get(t, me.ID).IsAdmin() {
		t.Errorf("a session, or admin, while kipitid is down")
	}
	// The link held: it isn't made twice (kipitrek let a held link retry; the sign-in finishes it instead).
	_, _, err = e.svc.LinkHome(ctx, admin, pw, "")
	is(t, "linking again", err, accounts.ErrLinkExpired)

	e.k.LinkedErr = nil
	u, token, err := e.svc.SignInHome(ctx, admin)
	if owed := e.get(t, me.ID).LinkOwed; err != nil || token == "" || u.ID != me.ID || owed || !u.IsAdmin() {
		t.Errorf("sign-in = %+v, %v, owed %v", u, err, owed)
	}
	if !slices.Equal(e.k.Paid, []string{me.ID}) {
		t.Errorf("linked = %v", e.k.Paid)
	}
	e.signIn(t, admin)
	if len(e.k.Paid) != 1 {
		t.Errorf("settled twice: %v", e.k.Paid)
	}
}

// A first sign-in racing the sync, which makes the person meanwhile: they are that person, on the app.
func TestSignInHomeRacesSync(t *testing.T) {
	e := newHomeEnv(t, false, true)
	e.repos.Racing(func() { e.repos.Racing(nil); e.k.Sync(homeIssuer, ana.Subject, "Ana") })
	u, _, _ := e.signIn(t, ana)
	if users, _ := e.repos.ListUsers(ctx); u.Email != "ana@example.com" || len(users) != 1 || e.identityOf(ana.Subject) != u.ID {
		t.Errorf("signed in as %+v; %d users", u, len(users))
	}
}

// The accounts linked before the app knew kipitid, or while it was down, send kipitid their friendships once
// connected; one kipitid doesn't take stays owed.
func TestFinishLinks(t *testing.T) {
	e := newHomeEnv(t, false, false)
	if err := e.svc.FinishLinks(ctx); err != nil {
		t.Errorf("not connected: %v", err)
	}
	e = newHomeEnv(t, false, true)
	a, _, _ := e.signIn(t, ana)
	b, _, _ := e.signIn(t, accounts.Identity{Subject: "sub-bo", Email: "bo@b.c"})
	e.k.Owes(a.ID)
	if err := e.svc.FinishLinks(ctx); err != nil {
		t.Fatal(err)
	}
	if owed, _ := e.k.OwedLinks(ctx); !slices.Equal(e.k.Paid, []string{a.ID}) || len(owed) != 0 {
		t.Errorf("linked = %v, owed %v", e.k.Paid, owed)
	}
	e.k.Owes(b.ID)
	e.k.LinkedErr = errors.New("down")
	if err := e.svc.FinishLinks(ctx); err == nil {
		t.Error("kipitid down: no error")
	}
	if owed, _ := e.k.OwedLinks(ctx); !slices.Equal(owed, []string{b.ID}) {
		t.Errorf("owed %v", owed)
	}
	e.k.LinkedErr = nil
	for _, m := range []string{"SettleLink", "OwedLinks"} {
		e.repos.Fail[m] = true
		is(t, m, e.svc.FinishLinks(ctx), errStorage)
		e.repos.Fail[m] = false
	}
}

// A sign-in kipitid made before it signed the person out everywhere, or while it bans them, starts no session: one
// held meanwhile (waiting to link, say) is refused too, and so is a session one started anyway, which goes. A ban
// ends the sessions from before it for good: lifting it lets the person sign in again. One from a sign-in since holds.
func TestSignInHomeAfterSignOut(t *testing.T) {
	e := newHomeEnv(t, false, true)
	now := e.clock.Now()
	me, _, token := e.signIn(t, withAuthTime(ana, now))
	e.clock.Advance(time.Minute)
	held := withAuthTime(ana, now.Add(30*time.Second))
	e.k.SignOutEverywhere(me.ID, now.Add(45*time.Second))
	_, _, err := e.svc.SignInHome(ctx, held)
	is(t, "held past the sign-out", err, accounts.ErrSignInRevoked)
	if !hasKind(e.repos.Events(), accounts.AuditExternalRefused, "kipitid: sign_in_revoked") {
		t.Errorf("audit %v", e.repos.Kinds())
	}
	// One that started anyway, its sign-in finished after the sync's revoke ran: it ends at its first use.
	e.putSession(t, me.ID, "held", held.AuthTime, false, "ext")
	_, _, err = e.svc.Authenticate(ctx, "held")
	is(t, "a session held past the sign-out", err, accounts.ErrSignedOut)
	if _, err := e.repos.GetSession(ctx, accounts.HashToken("held")); !errors.Is(err, accounts.ErrNotFound) {
		t.Error("the session held past the sign-out is kept")
	}
	_, _, err = e.svc.Authenticate(ctx, token)
	is(t, "a session from before the sign-out", err, accounts.ErrSignedOut)
	// Signed out within the second of the sign-in there: the ID token's auth_time has no finer precision.
	sameSecond := withAuthTime(ana, now.Add(45*time.Second))
	_, _, token = e.signIn(t, sameSecond)
	e.session(t, token)

	e.k.Ban(me.ID, true)
	_, _, err = e.svc.SignInHome(ctx, withAuthTime(ana, e.clock.Now()))
	is(t, "banned at kipitid", err, accounts.ErrBanned)
	_, _, err = e.svc.Authenticate(ctx, token)
	is(t, "a session from before the ban", err, accounts.ErrSignedOut)
	e.k.Ban(me.ID, false)
	_, _, err = e.svc.Authenticate(ctx, token)
	is(t, "a session from before the ban, lifted", err, accounts.ErrSignedOut)
	_, _, token = e.signIn(t, withAuthTime(ana, e.clock.Now()))
	e.session(t, token)
}

// A ban at kipitid of the person its sync made refuses their first sign-in: they don't join.
func TestSignInHomeBannedPerson(t *testing.T) {
	e := newHomeEnv(t, false, true)
	p := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	e.k.Ban(p.ID, true)
	_, _, err := e.svc.SignInHome(ctx, ana)
	is(t, "banned", err, accounts.ErrBanned)
	if e.get(t, p.ID).Email != "" {
		t.Error("joined")
	}
}

// A link held past a sign-out everywhere, or a ban, of the person kipitid's sync made is refused before it links
// anything.
func TestLinkHeldPastSignOut(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, true, false)
	p := e.k.Sync(homeIssuer, bo.Subject, "Bo")
	now := e.clock.Now()
	e.k.SignOutEverywhere(p.ID, now.Add(-30*time.Second))
	_, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, now.Add(-time.Minute)), pw, "")
	is(t, "link", err, accounts.ErrSignInRevoked)
	if got := e.get(t, me.ID); e.identityOf(bo.Subject) != p.ID || got.PasswordHash == "" || len(e.k.Paid) != 0 {
		t.Errorf("after: %+v, linked %v", got, e.k.Paid)
	}
	e.k.Ban(p.ID, true)
	_, _, err = e.svc.LinkHome(ctx, withAuthTime(bo, now), pw, "")
	is(t, "banned", err, accounts.ErrBanned)
	e.k.Ban(p.ID, false)
	if _, _, err := e.svc.LinkHome(ctx, withAuthTime(bo, now.Add(-time.Second)), pw, ""); err != nil {
		t.Errorf("fresh = %v", err)
	}
}

// A link kipitid's store refuses (the account linked, or the subject given an account, meanwhile) is expired.
func TestLinkHomeRefusedByKipitid(t *testing.T) {
	e, me, _ := newLinkEnv(t, false, true, false)
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		_, _ = e.repos.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: me.ID, Issuer: homeIssuer, Subject: "sub-other"})
	})
	_, _, err := e.svc.LinkHome(ctx, bo, pw, "")
	is(t, "link", err, accounts.ErrLinkExpired)
	e.repos.Fail["HandOver"] = true
	_, _, err = e.svc.LinkHome(ctx, accounts.Identity{Subject: "sub-x", Email: "admin@example.com"}, pw, "")
	is(t, "storage", err, errStorage)
}

// A sign-in waiting for its second factor is still the provider's: kipitid banning the person or signing them out
// everywhere meanwhile refuses it, and the session dates from the sign-in at the provider, not from the second step.
func TestSecondStepAtHome(t *testing.T) {
	for _, tc := range []struct {
		name string
		then func(e *homeEnv, id string)
		want error
	}{
		{name: "nothing meanwhile", then: func(*homeEnv, string) {}},
		{name: "signed out everywhere", want: accounts.ErrSignInRevoked,
			then: func(e *homeEnv, id string) { e.k.SignOutEverywhere(id, e.clock.Now()) }},
		{name: "banned", want: accounts.ErrBanned, then: func(e *homeEnv, id string) { e.k.Ban(id, true) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newHomeEnv(t, false, true)
			me, _, token := e.signIn(t, withAuthTime(ana, e.clock.Now()))
			secret, _, _ := e.enroll(t, token)
			authAt := e.clock.Now()
			_, _, err := e.svc.SignInHome(ctx, withAuthTime(ana, authAt))
			var step *accounts.SecondStep
			if !errors.As(err, &step) {
				t.Fatalf("want a second step: %v", err)
			}
			e.clock.Advance(40 * time.Second)
			tc.then(e, me.ID)
			e.clock.Advance(2 * time.Second)
			_, tok, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
			is(t, "finish", err, tc.want)
			if tc.want != nil {
				return
			}
			if _, sess := e.session(t, tok); !sess.CreatedAt.Equal(authAt) {
				t.Errorf("session from %v, signed in at the provider at %v", sess.CreatedAt, authAt)
			}
		})
	}
}

// A person kipitid's sync made joins on their first sign-in, kipitid disconnected since too.
func TestSignInHomeJoinsDisconnected(t *testing.T) {
	e := newHomeEnv(t, false, true)
	p := e.k.Sync(homeIssuer, ana.Subject, "Ana")
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Kipitid = nil })
	u, token, err := e.svc.SignInHome(ctx, ana)
	if err != nil || token == "" || u.ID != p.ID || e.get(t, p.ID).Email != "ana@example.com" {
		t.Errorf("sign-in = %+v, %v", u, err)
	}
}

// An account the provider makes while it isn't kipitid keeps its own profile, which it owes kipitid should the
// provider become kipitid; one kipitid makes owes nothing (kipitfit's TestOIDCUserOwesKipitid). Once kipitid is the
// provider, the account's next sign-in pays the link before its session starts.
func TestSignInHomeOwesKipitid(t *testing.T) {
	e := newHomeEnv(t, false, false)
	if u, _, err := e.svc.SignInHome(ctx, ana); err != nil || !e.get(t, u.ID).LinkOwed {
		t.Errorf("not kipitid = %+v, %v", e.get(t, u.ID), err)
	}
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Kipitid = e.k })
	u, token, err := e.svc.SignInHome(ctx, ana)
	if err != nil || token == "" || e.get(t, u.ID).LinkOwed || !slices.Equal(e.k.Paid, []string{u.ID}) {
		t.Errorf("once kipitid = %+v, %v, linked %v", e.get(t, u.ID), err, e.k.Paid)
	}

	e = newHomeEnv(t, false, true)
	if u, _, err := e.svc.SignInHome(ctx, ana); err != nil || e.get(t, u.ID).LinkOwed {
		t.Errorf("kipitid = %+v, %v", e.get(t, u.ID), err)
	}
}
