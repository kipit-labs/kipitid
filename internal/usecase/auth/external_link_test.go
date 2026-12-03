package auth

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// session is the live session of token.
func (e *env) session(t *testing.T, token string) (domain.User, domain.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	return u, sess
}

// Linking needs the account's own session and password, plus its second factor lately when it has one; the identity
// then signs in to it.
func TestLink(t *testing.T) {
	e := newExtEnv(t)
	bo, boToken := e.member(t, e.admin, "bo@b.c", "Bo")
	_, sess := e.session(t, boToken)
	_, err := e.svc.StartLink(ctx, bo, sess, e.link.ID, "wrong")
	is(t, "wrong password", err, ErrWrongPassword)
	_, err = e.svc.StartLink(ctx, bo, sess, "nope", pw)
	is(t, "unknown provider", err, domain.ErrNotFound)

	st, err := e.svc.StartLink(ctx, bo, sess, e.link.ID, pw)
	if err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "bo-sub", Email: "bo@gmail.test"}
	done, err := e.finish(t, st)
	if err != nil || done.Session != "" || done.Next != "/" || done.User.ID != bo.ID {
		t.Fatalf("linked %+v, %v", done, err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditExternalLinked || ev.Email != "bo@b.c" || ev.Detail != "Google" {
		t.Errorf("audit %+v", ev)
	}
	got, err := e.svc.Identities(ctx, bo)
	if err != nil || !got.Password || len(got.Identities) != 1 || got.Identities[0].Provider != "Google" || got.Identities[0].ProviderID != e.link.ID ||
		got.Identities[0].Email != "bo@gmail.test" {
		t.Fatalf("identities %+v, %v", got, err)
	}
	done, err = e.finish(t, e.start(t, e.link.ID, "/"))
	if e.signedIn(t, done, err); done.User.ID != bo.ID {
		t.Fatalf("signed in as %+v", done.User)
	}

	// Linking it again changes nothing; Ana's identity stays hers.
	for _, sub := range []string{"bo-sub", "ana-sub"} {
		st, _ = e.svc.StartLink(ctx, bo, sess, e.link.ID, pw)
		e.fed.claims = domain.ExternalClaims{Subject: sub}
		_, err = e.finish(t, st)
		if sub == "ana-sub" {
			is(t, "Ana's", err, ErrExternalLinkedElsewhere)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := e.svc.Identities(ctx, bo); len(got.Identities) != 1 {
		t.Errorf("identities %+v", got)
	}

	// Signed out before coming back: nothing is linked.
	st, _ = e.svc.StartLink(ctx, bo, sess, e.link.ID, pw)
	if err := e.svc.Logout(ctx, boToken); err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "bo-other"}
	_, err = e.finish(t, st)
	is(t, "signed out", err, ErrExternalExpired)
}

func TestLinkStepUp(t *testing.T) {
	e := newExtEnv(t)
	e.enroll(t, e.anaToken)
	e.clock.Advance(AdminMFAWindow)
	ana, sess := e.session(t, e.anaToken)
	_, err := e.svc.StartLink(ctx, ana, sess, e.link.ID, pw)
	is(t, "second factor too long ago", err, ErrStepUpRequired)
	is(t, "unlink too", e.svc.Unlink(ctx, ana, sess, "any", pw), ErrStepUpRequired)
}

// An account made by a provider has no password: once it confirmed it's them there, it links and unlinks, never its
// last way in.
func TestPasswordlessIdentities(t *testing.T) {
	e := newExtEnv(t)
	zoe, sess, token := e.zoe(t)
	if err := e.confirm(t, zoe, sess, e.make, "zoe-sub"); err != nil {
		t.Fatal(err)
	}
	_, sess = e.session(t, token)

	got, _ := e.svc.Identities(ctx, zoe)
	if got.Password || len(got.Identities) != 1 {
		t.Fatalf("identities %+v", got)
	}
	is(t, "the last one", e.svc.Unlink(ctx, zoe, sess, got.Identities[0].ID, ""), ErrLastSignIn)

	st, err := e.svc.StartLink(ctx, zoe, sess, e.link.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-google"}
	if _, err := e.finish(t, st); err != nil {
		t.Fatal(err)
	}
	is(t, "someone else's", e.svc.Unlink(ctx, zoe, sess, "nope", ""), domain.ErrNotFound)
	if err := e.svc.Unlink(ctx, zoe, sess, got.Identities[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditExternalUnlinked || ev.Email != "zoe@home.test" || ev.Detail != "Home" {
		t.Errorf("audit %+v", ev)
	}

	// The identity of a removed provider still shows, by its issuer.
	if err := e.svc.RemoveProvider(ctx, e.admin, e.link.ID); err == nil {
		t.Fatal("removed Zoé's only way in")
	}
	e.repos.Fail["ListIdentities"] = true
	_, err = e.svc.Identities(ctx, zoe)
	is(t, "storage", err, errStorage)
}

func TestUnlinkWithPassword(t *testing.T) {
	e := newExtEnv(t)
	_, sess := e.session(t, e.anaToken)
	ids, _ := e.svc.Identities(ctx, e.ana)
	is(t, "wrong password", e.svc.Unlink(ctx, e.ana, sess, ids.Identities[0].ID, "wrong"), ErrWrongPassword)
	if err := e.svc.Unlink(ctx, e.ana, sess, ids.Identities[0].ID, pw); err != nil {
		t.Fatal(err)
	}
	// A removed provider's identities show by issuer.
	gone := e.provider(t, e.admin, ProviderInput{Name: "Gone", Issuer: "https://gone.test", ClientID: "c", ClientSecret: "s"})
	if _, err := e.repos.LinkIdentity(ctx, domain.ExternalIdentity{UserID: e.ana.ID, Issuer: gone.Issuer, Subject: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RemoveProvider(ctx, e.admin, gone.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.svc.Identities(ctx, e.ana); got.Identities[0].Provider != "https://gone.test" || got.Identities[0].ProviderID != "" {
		t.Errorf("identities %+v", got)
	}
}

// An invite is accepted with a provider instead of a password: the account has the invite's email.
func TestExternalInvite(t *testing.T) {
	e := newExtEnv(t)
	inv, err := e.svc.CreateInvite(ctx, e.admin, "zoe@b.c", false)
	if err != nil {
		t.Fatal(err)
	}
	token := tokenOf(t, inv.Link)
	_, err = e.svc.StartExternalInvite(ctx, e.link.ID, token, strings.Repeat("a", accounts.MaxName+1), fresh())
	is(t, "long name", err, ErrNameTooLong)
	_, err = e.svc.StartExternalInvite(ctx, "nope", token, "Zoé", fresh())
	is(t, "unknown provider", err, domain.ErrNotFound)
	_, err = e.svc.StartExternalInvite(ctx, e.link.ID, token, "Zoé", "")
	is(t, "no username", err, ErrInvalidUsername)
	st, err := e.svc.StartExternalInvite(ctx, e.link.ID, token, "Zoé", e.admin.Username)
	if err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub"}
	_, err = e.finish(t, st)
	is(t, "the admin's username", err, domain.ErrUsernameTaken)

	// The identity has an account: no second one.
	st, err = e.svc.StartExternalInvite(ctx, e.link.ID, token, "Zoé", fresh())
	if err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	done, err := e.finish(t, st)
	is(t, "Ana's identity", err, ErrExternalLinkedElsewhere)
	if done.Page != "/invite#token="+url.QueryEscape(token) {
		t.Errorf("page %q", done.Page)
	}

	st, _ = e.svc.StartExternalInvite(ctx, e.link.ID, token, " Zoé ", "Zoe")
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", Email: "zoe@gmail.test"}
	done, err = e.finish(t, st)
	sess := e.signedIn(t, done, err)
	if done.User.Email != "zoe@b.c" || done.User.Name != "Zoé" || done.User.Username != "zoe" || done.User.PasswordHash != "" || done.Next != "/" ||
		sess.AMR[0] != "ext" {
		t.Fatalf("accepted %+v", done)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != domain.AuditInviteAccepted || ev.Detail != "Google" {
		t.Errorf("audit %+v", ev)
	}

	st, _ = e.svc.StartExternalInvite(ctx, e.link.ID, token, "Zoé", fresh())
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-2"}
	_, err = e.finish(t, st)
	is(t, "used", err, ErrInvalidInvite)

	inv, _ = e.svc.CreateInvite(ctx, e.admin, "yan@b.c", false)
	st, _ = e.svc.StartExternalInvite(ctx, e.link.ID, tokenOf(t, inv.Link), "Yan", fresh())
	e.clock.Advance(time.Minute)
	e.repos.Fail["CreateUser"] = true
	e.fed.claims = domain.ExternalClaims{Subject: "yan-sub"}
	_, err = e.finish(t, st)
	is(t, "storage", err, errStorage)

	// The username was free when the flow started, and taken by the time the provider answered.
	e.repos.Fail["CreateUser"] = false
	inv, _ = e.svc.CreateInvite(ctx, e.admin, "wu@b.c", false)
	st, _ = e.svc.StartExternalInvite(ctx, e.link.ID, tokenOf(t, inv.Link), "Wu", "zoe")
	e.fed.claims = domain.ExternalClaims{Subject: "wu-sub"}
	_, err = e.finish(t, st)
	is(t, "username taken", err, domain.ErrUsernameTaken)

	// The email got an account of its own since the invite.
	inv, _ = e.svc.CreateInvite(ctx, e.admin, "vi@b.c", false)
	st, _ = e.svc.StartExternalInvite(ctx, e.link.ID, tokenOf(t, inv.Link), "Vi", fresh())
	if _, err := e.repos.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "vi@b.c", Username: fresh()}}); err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "vi-sub"}
	_, err = e.finish(t, st)
	is(t, "email taken since", err, ErrEmailTaken)
}

// An identity linked elsewhere while the browser was at the provider isn't linked twice.
func TestLinkRace(t *testing.T) {
	e := newExtEnv(t)
	bo, token := e.member(t, e.admin, "bo@b.c", "Bo")
	_, sess := e.session(t, token)
	st, err := e.svc.StartLink(ctx, bo, sess, e.link.ID, pw)
	if err != nil {
		t.Fatal(err)
	}
	e.repos.ext.racing = func() {
		e.repos.ext.identities["race"] = domain.ExternalIdentity{ID: "race", UserID: e.ana.ID, Issuer: idp, Subject: "bo-sub"}
	}
	e.fed.claims = domain.ExternalClaims{Subject: "bo-sub"}
	_, err = e.finish(t, st)
	is(t, "linked meanwhile", err, ErrExternalLinkedElsewhere)
}

// A storage failure fails the flow, unaudited as a refusal: nothing was refused.
func TestExternalStorage(t *testing.T) {
	for _, tc := range []struct {
		method, purpose string
		claims          domain.ExternalClaims
	}{
		{"GetProvider", "sign-in", domain.ExternalClaims{Subject: "ana-sub"}},
		{"GetUser", "sign-in", domain.ExternalClaims{Subject: "ana-sub"}},
		{"GetUserByEmail", "create", domain.ExternalClaims{Subject: "new", Email: "x@home.test", EmailVerified: true}},
		{"GetUser", "link", domain.ExternalClaims{Subject: "bo-sub"}},
		{"GetIdentity", "link", domain.ExternalClaims{Subject: "bo-sub"}},
		{"LinkIdentity", "link", domain.ExternalClaims{Subject: "bo-sub"}},
		{"GetIdentity", "invite", domain.ExternalClaims{Subject: "bo-sub"}},
	} {
		t.Run(tc.method+" "+tc.purpose, func(t *testing.T) {
			e := newExtEnv(t)
			var st ExternalStart
			var err error
			switch tc.purpose {
			case "link":
				_, sess := e.session(t, e.anaToken)
				st, err = e.svc.StartLink(ctx, e.ana, sess, e.link.ID, pw)
			case "invite":
				inv, _ := e.svc.CreateInvite(ctx, e.admin, "bo@b.c", false)
				st, err = e.svc.StartExternalInvite(ctx, e.link.ID, tokenOf(t, inv.Link), "Bo", fresh())
			case "create":
				st, err = e.svc.StartExternal(ctx, e.make.ID, "/", "")
			default:
				st, err = e.svc.StartExternal(ctx, e.link.ID, "/", "")
			}
			if err != nil {
				t.Fatal(err)
			}
			e.fed.claims = tc.claims
			e.repos.Fail[tc.method] = true
			n := len(e.repos.Events())
			_, err = e.finish(t, st)
			is(t, tc.method, err, errStorage)
			if len(e.repos.Events()) != n {
				t.Errorf("audited %v", e.repos.Kinds()[n:])
			}
		})
	}
}

// The provider removed while the browser was there, after its callback found it: nothing is linked or made, and the
// flow has expired.
func TestProviderRemovedMeanwhile(t *testing.T) {
	for _, purpose := range []string{"create", "link", "invite"} {
		t.Run(purpose, func(t *testing.T) {
			e := newExtEnv(t)
			var st ExternalStart
			p := e.link
			switch purpose {
			case "create":
				p = e.make
				st = e.start(t, p.ID, "/")
			case "link":
				_, sess := e.session(t, e.anaToken)
				st, _ = e.svc.StartLink(ctx, e.ana, sess, p.ID, pw)
			case "invite":
				inv, _ := e.svc.CreateInvite(ctx, e.admin, "zoe@home.test", false)
				st, _ = e.svc.StartExternalInvite(ctx, p.ID, tokenOf(t, inv.Link), "Zoé", fresh())
			}
			e.fed.claims = domain.ExternalClaims{Subject: "new-sub", Email: "zoe@home.test", EmailVerified: true}
			e.repos.ext.racing = func() { delete(e.repos.ext.providers, p.ID) }
			_, err := e.finish(t, st)
			is(t, purpose, err, ErrExternalExpired)
			if _, err := e.repos.GetUserByEmail(ctx, "zoe@home.test"); err == nil {
				t.Error("an account was made")
			}
		})
	}
}
