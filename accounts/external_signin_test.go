package accounts_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

func TestExternalSignIn(t *testing.T) {
	e := newExtEnv(t)
	signedInThere := e.clock.Now().Add(-2 * time.Hour)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub", Email: "ana@gmail.test", AuthTime: signedInThere}
	st := e.start(t, e.link.ID, "/")
	if fl := e.fed.Flows[0]; fl.State != st.State || fl.Nonce == "" || len(fl.Verifier) < 43 || fl.Fresh ||
		fl.RedirectURL != "https://id.example"+callback {
		t.Fatalf("flow %+v", fl)
	}
	done, err := e.finish(t, st)
	sess := e.signedIn(t, done, err)
	if done.User.ID != e.ana.ID || done.Next != "/" || e.fed.Secret != "s3cret" {
		t.Fatalf("done %+v, secret %q", done, e.fed.Secret)
	}
	// A provider's sign-in is not the app's second factor; the session dates from it.
	if !slices.Equal(sess.AMR, []string{"ext"}) || sess.MFAAt != nil || !sess.CreatedAt.Equal(signedInThere) {
		t.Fatalf("session %+v", sess)
	}
	if ev := e.lastEvent(); ev.Kind != accounts.AuditSignIn || ev.Email != "ana@b.c" || ev.Detail != "ext Google" {
		t.Errorf("audit %+v", ev)
	}
	if ids, _ := e.repos.ListIdentities(ctx, e.ana.ID); ids[0].Email != "ana@gmail.test" || ids[0].LastUsedAt == nil {
		t.Errorf("identity %+v", ids[0])
	}

	// Each state works once, from the browser that started it, for 10 minutes.
	_, err = e.finish(t, st)
	is(t, "used twice", err, accounts.ErrExternalExpired)
	st = e.start(t, e.link.ID, "/")
	_, err = e.svc.FinishExternal(ctx, "another browser's", url.Values{"state": {st.State}})
	is(t, "another browser", err, accounts.ErrExternalExpired)
	_, err = e.finish(t, st)
	is(t, "tried in another browser first", err, accounts.ErrExternalExpired)
	if ev := e.lastEvent(); ev.Kind != accounts.AuditExternalRefused || ev.Detail != "external_expired" {
		t.Errorf("audit %+v", ev)
	}

	// A state the app doesn't know (made up, empty, or too late) isn't audited: anyone can send one.
	n := len(e.repos.Events())
	st = e.start(t, e.link.ID, "/")
	e.clock.Advance(accounts.ExternalFlowTTL)
	_, err = e.finish(t, st)
	is(t, "too late", err, accounts.ErrExternalExpired)
	for _, state := range []string{"", "made-up"} {
		_, err = e.svc.FinishExternal(ctx, state, url.Values{"state": {state}})
		is(t, "state "+state, err, accounts.ErrExternalExpired)
	}
	if len(e.repos.Events()) != n {
		t.Errorf("audited %v", e.repos.Kinds()[n:])
	}
}

// A provider saying a time to come signed in now; one not saying when counts as long ago as a session lasts, so no
// app's max_age takes it for recent.
func TestExternalAuthTime(t *testing.T) {
	e := newExtEnv(t)
	for at, want := range map[time.Time]time.Time{{}: e.clock.Now().Add(-accounts.SessionTTL), e.clock.Now().Add(time.Hour): e.clock.Now()} {
		e.fed.Identity = accounts.Identity{Subject: "ana-sub", AuthTime: at}
		done, err := e.finish(t, e.start(t, e.link.ID, "/"))
		if sess := e.signedIn(t, done, err); !sess.CreatedAt.Equal(want) {
			t.Errorf("auth time %v: session from %v", at, sess.CreatedAt)
		}
	}
}

// Someone no account is linked to: refused by a link-only provider; a creating one makes them an account from a
// verified email of its domains, never by linking an existing one.
func TestExternalUnknown(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   accounts.Identity
		link bool
		want *accounts.Error
	}{
		{"link only", accounts.Identity{Subject: "new", Email: "zoe@home.test", EmailVerified: true}, true, accounts.ErrExternalNotLinked},
		{"unverified", accounts.Identity{Subject: "new", Email: "zoe@home.test"}, false, accounts.ErrExternalUnverified},
		{"no email", accounts.Identity{Subject: "new", EmailVerified: true}, false, accounts.ErrExternalUnverified},
		{"not an email", accounts.Identity{Subject: "new", Email: "zoe", EmailVerified: true}, false, accounts.ErrExternalUnverified},
		{"another domain", accounts.Identity{Subject: "new", Email: "zoe@gmail.test", EmailVerified: true}, false, accounts.ErrExternalDomain},
		{"a subdomain", accounts.Identity{Subject: "new", Email: "zoe@evil.home.test", EmailVerified: true}, false, accounts.ErrExternalDomain},
		{"an account's email at another domain", accounts.Identity{Subject: "new", Email: "Ana@b.c", EmailVerified: true}, false, accounts.ErrExternalDomain},
		{"no subject", accounts.Identity{Email: "zoe@home.test", EmailVerified: true}, false, accounts.ErrProviderRefused},
		{"another issuer", accounts.Identity{Issuer: "https://evil.test", Subject: "new", Email: "zoe@home.test", EmailVerified: true}, false, accounts.ErrProviderRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			e.fed.Identity = tc.id
			p := e.make
			if tc.link {
				p = e.link
			}
			_, err := e.finish(t, e.start(t, p.ID, "/"))
			is(t, tc.name, err, tc.want)
			if ev := e.lastEvent(); ev.Kind != accounts.AuditExternalRefused || ev.Detail != p.Name+": "+tc.want.Code {
				t.Errorf("audit %+v", ev)
			}
		})
	}
}

func TestExternalCreate(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", Email: "Zoe@Home.test", EmailVerified: true, Name: "Zoé"}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	u, _ := e.repos.GetUserByEmail(ctx, "zoe@home.test")
	if done.User.ID != u.ID || u.Name != "Zoé" || u.PasswordHash != "" || u.IsAdmin() || u.EmailVerifiedAt == nil {
		t.Fatalf("created %+v", u)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != accounts.AuditRegistered || ev.Detail != "Home" {
		t.Errorf("audit %+v", ev)
	}
	// Signing in again finds the account.
	done, err = e.finish(t, e.start(t, e.make.ID, "/"))
	if e.signedIn(t, done, err); done.User.ID != u.ID {
		t.Fatalf("again %+v", done)
	}
	// The email belongs to an account: its owner links the provider from it.
	e.fed.Identity = accounts.Identity{Subject: "other", Email: "zoe@home.test", EmailVerified: true}
	_, err = e.finish(t, e.start(t, e.make.ID, "/"))
	is(t, "email taken", err, accounts.ErrExternalEmailTaken)

	// Any domain when none is listed.
	open := e.provider("Open", "https://open.test", accounts.ProviderCreate)
	e.fed.Identity = accounts.Identity{Subject: "x", Email: "x@anywhere.test", EmailVerified: true}
	done, err = e.finish(t, e.start(t, open.ID, "/"))
	e.signedIn(t, done, err)

	// The provider's username, when valid and free; none otherwise.
	for _, c := range []struct{ sub, username, want string }{
		{"u1", " Yan ", "yan"}, {"u2", "yan", ""}, {"u3", "y a n", ""}, {"u4", "admin", ""},
	} {
		e.fed.Identity = accounts.Identity{Subject: c.sub, Email: c.sub + "@anywhere.test", EmailVerified: true, Username: c.username}
		done, err = e.finish(t, e.start(t, open.ID, "/"))
		if e.signedIn(t, done, err); done.User.Username != c.want {
			t.Errorf("%q: username %q", c.username, done.User.Username)
		}
	}

	e.repos.Fail["CreateUser"] = true
	e.fed.Identity = accounts.Identity{Subject: "y", Email: "y@anywhere.test", EmailVerified: true}
	_, err = e.finish(t, e.start(t, open.ID, "/"))
	is(t, "storage", err, errStorage)
}

// An account with a second factor passes it after the provider, as after a password: only then is it admin.
func TestExternalSecondStep(t *testing.T) {
	e := newExtEnv(t)
	secret, _, _ := e.enroll(t, e.anaToken)
	e.clock.Advance(30 * time.Second)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	_, err := e.finish(t, e.start(t, e.link.ID, "/"))
	var step *accounts.SecondStep
	if !errors.As(err, &step) || !slices.Contains(step.Methods, "totp") {
		t.Fatalf("err = %v", err)
	}
	if ev := e.lastEvent(); ev.Kind != accounts.AuditSignInPending || ev.Detail != "ext" {
		t.Errorf("audit %+v", ev)
	}
	_, token, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	if err != nil {
		t.Fatal(err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, token); !slices.Equal(sess.AMR, []string{"ext", "otp", "mfa"}) || sess.MFAAt == nil {
		t.Fatalf("session %+v", sess)
	}
}

// Whether the provider must ask for the credentials again is the app's to say (Options.NeedsFresh), from the page and
// the browser's session; a sign-in older than the request is refused.
func TestExternalNeedsFresh(t *testing.T) {
	e := newExtEnv(t)
	var asked [2]string
	e.svc.SetOptions(func(o *accounts.Options[user]) {
		o.NeedsFresh = func(_ context.Context, page, token string) (bool, error) {
			asked = [2]string{page, token}
			if page == "/broken" {
				return false, errStorage
			}
			return page == "/fresh", nil
		}
	})
	e.fed.Identity = accounts.Identity{Subject: "ana-sub", AuthTime: e.clock.Now().Add(-2 * time.Minute)}
	st, err := e.svc.StartExternal(ctx, e.link.ID, "/fresh", e.anaToken)
	if err != nil || !e.fed.Last().Fresh || asked != [2]string{"/fresh", e.anaToken} {
		t.Fatalf("start %v, asked %v, flow %+v", err, asked, e.fed.Last())
	}
	done, err := e.finish(t, st)
	is(t, "stale", err, accounts.ErrExternalNotFresh)
	if done.Page != "/fresh" {
		t.Errorf("page %q", done.Page)
	}
	e.fed.Identity.AuthTime = time.Time{}
	_, err = e.finish(t, e.start(t, e.link.ID, "/fresh"))
	is(t, "not said", err, accounts.ErrExternalNotFresh)
	e.fed.Identity.AuthTime = e.clock.Now().Add(-30 * time.Second) // clock skew
	done, err = e.finish(t, e.start(t, e.link.ID, "/fresh"))
	// Signed in again for this request: the session starts now, not at the provider's skewed time before the request.
	if sess := e.signedIn(t, done, err); !sess.CreatedAt.Equal(e.clock.Now()) {
		t.Errorf("fresh session from %v", sess.CreatedAt)
	}
	if _, err := e.svc.StartExternal(ctx, e.link.ID, "/", ""); err != nil || e.fed.Last().Fresh {
		t.Errorf("not asked fresh: %v, %+v", err, e.fed.Last())
	}
	_, err = e.svc.StartExternal(ctx, e.link.ID, "/broken", "")
	is(t, "storage", err, errStorage)
}

// The page to come back to is a path on the app: a sign-in can't be made to land elsewhere.
func TestExternalPage(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	for page, want := range map[string]string{"/": "/", "/?authRequest=a%20b": "/?authRequest=a%20b", "": "/", "//evil.test": "/",
		"https://evil.test": "/", "/\\evil.test": "/", "/\t/evil.test": "/", "/\x00": "/", "/admin": "/admin"} {
		done, err := e.finish(t, e.start(t, e.link.ID, page))
		if err != nil || done.Next != want || done.Page != want {
			t.Errorf("%q: next %q, %v", page, done.Next, err)
		}
	}
}

func TestExternalFailures(t *testing.T) {
	e := newExtEnv(t)
	_, err := e.svc.StartExternal(ctx, "nope", "/", "")
	is(t, "unknown provider", err, accounts.ErrNotFound)
	e.fed.Down = true
	_, err = e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "down", err, accounts.ErrProviderUnavailable)
	e.fed.Down = false

	e.fed.Err = fmt.Errorf("%w: access_denied", accounts.ErrProviderRefused)
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "refused", err, accounts.ErrProviderRefused)
	if ev := e.lastEvent(); ev.Kind != accounts.AuditExternalRefused || ev.Detail != "Google: provider_refused" {
		t.Errorf("audit %+v", ev)
	}
	e.fed.Err = errors.New("timeout")
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "down at the end", err, accounts.ErrProviderUnavailable)
	e.fed.Err = nil

	// The provider was removed while the browser was there.
	st := e.start(t, e.make.ID, "/")
	e.repos.RemoveProvider(e.make.ID)
	_, err = e.finish(t, st)
	is(t, "removed", err, accounts.ErrExternalExpired)

	// A secret the key doesn't open (the app's key changed).
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = otherKey{} })
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "other key", err, accounts.ErrProviderUnavailable)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = accountstest.Secrets{} })

	// Banned: told only once the provider said who it is.
	if err := e.svc.Ban(ctx, e.admin, e.ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "banned", err, accounts.ErrBanned)

	e.repos.Fail["GetIdentity"] = true
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "storage", err, errStorage)
}

// Without the key to open their secrets, or without the protocol, no provider's flow starts or ends.
func TestExternalUnavailable(t *testing.T) {
	e := newExtEnv(t)
	st := e.start(t, e.link.ID, "/")
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = nil })
	_, err := e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "start", err, accounts.ErrProviderUnavailable)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	_, err = e.finish(t, st)
	is(t, "finish", err, accounts.ErrProviderUnavailable)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets, o.Federation = accountstest.Secrets{}, nil })
	_, err = e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "no federation", err, accounts.ErrProviderUnavailable)
}

// The provider's username, taken here, is left out: the account picks one later.
func TestExternalCreateUsernameTaken(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, Username: e.ana.Username}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	if done.User.Email != "zoe@home.test" || done.User.Username != "" {
		t.Errorf("created %+v", done.User)
	}
}

// An account made with the email while the browser was at the provider keeps it.
func TestExternalCreateRace(t *testing.T) {
	e := newExtEnv(t)
	e.repos.Racing(func() {
		e.repos.Racing(nil)
		if _, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "zoe@home.test", Username: fresh()}}); err != nil {
			t.Fatal(err)
		}
	})
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true}
	_, err := e.finish(t, e.start(t, e.make.ID, "/"))
	is(t, "email taken meanwhile", err, accounts.ErrExternalEmailTaken)
}
