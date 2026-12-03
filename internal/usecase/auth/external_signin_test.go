package auth

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// start starts signing in at providerID from page, signed out.
func (e *env) start(t *testing.T, providerID, page string) ExternalStart {
	t.Helper()
	st, err := e.svc.StartExternal(ctx, providerID, page, "")
	if err != nil || st.URL == "" || st.State == "" {
		t.Fatalf("start: %+v, %v", st, err)
	}
	return st
}

// finish comes back from the provider to the browser that started st.
func (e *env) finish(t *testing.T, st ExternalStart) (ExternalDone, error) {
	t.Helper()
	return e.svc.FinishExternal(ctx, st.State, url.Values{"state": {st.State}, "code": {"code"}})
}

// signedIn checks done signed someone in, and returns the session it made.
func (e *env) signedIn(t *testing.T, done ExternalDone, err error) domain.Session {
	t.Helper()
	if err != nil || done.Session == "" {
		t.Fatalf("not signed in: %+v, %v", done, err)
	}
	_, sess, err := e.svc.Authenticate(ctx, done.Session)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// lastEvent is the last audit event recorded.
func (e *env) lastEvent() domain.AuditEvent { return e.repos.Events()[len(e.repos.Events())-1] }

type extEnv struct {
	*env
	admin      domain.User
	link, make domain.ExternalProvider
	ana        domain.User
	anaToken   string
}

// newExtEnv has two providers: a link-only one Ana has linked, and one that creates accounts at home.test.
func newExtEnv(t *testing.T) *extEnv {
	t.Helper()
	return newExtEnvMail(t, false)
}

// newExtEnvMail is newExtEnv, mail on or off.
func newExtEnvMail(t *testing.T, mail bool) *extEnv {
	t.Helper()
	e := &extEnv{env: newEnv(t, mail, Options{Passkeys: &accountstest.WebAuthn{}})}
	e.admin = e.env.admin(t)
	e.ana, e.anaToken = e.member(t, e.admin, "ana@b.c", "Ana")
	e.link = e.provider(t, e.admin, ProviderInput{Name: "Google", Issuer: idp, ClientID: "kipitid", ClientSecret: "s3cret"})
	e.make = e.provider(t, e.admin, ProviderInput{Name: "Home", Issuer: "https://auth.home.test", ClientID: "kipitid", ClientSecret: "s",
		Policy: domain.ExternalCreate, Domains: []string{"home.test"}})
	if _, err := e.repos.LinkIdentity(ctx, domain.ExternalIdentity{UserID: e.ana.ID, Issuer: idp, Subject: "ana-sub"}); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestExternalSignIn(t *testing.T) {
	e := newExtEnv(t)
	signedInThere := e.clock.Now().Add(-2 * time.Hour)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub", Email: "ana@gmail.test", AuthTime: signedInThere}
	st := e.start(t, e.link.ID, "/")
	if fl := e.fed.flows[0]; fl.State != st.State || fl.Nonce == "" || len(fl.Verifier) < 43 || fl.Fresh ||
		fl.RedirectURL != "https://id.example"+ExternalCallbackPath {
		t.Fatalf("flow %+v", fl)
	}
	done, err := e.finish(t, st)
	sess := e.signedIn(t, done, err)
	if done.User.ID != e.ana.ID || done.Next != "/" || e.fed.secret != "s3cret" {
		t.Fatalf("done %+v, secret %q", done, e.fed.secret)
	}
	// A provider's sign-in is not kipitid's second factor; the session dates from it.
	if !slices.Equal(sess.AMR, []string{"ext"}) || sess.MFAAt != nil || !sess.CreatedAt.Equal(signedInThere) {
		t.Fatalf("session %+v", sess)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditSignIn || ev.Email != "ana@b.c" || ev.Detail != "ext Google" {
		t.Errorf("audit %+v", ev)
	}
	if ids, _ := e.repos.ListIdentities(ctx, e.ana.ID); ids[0].Email != "ana@gmail.test" || ids[0].LastUsedAt == nil {
		t.Errorf("identity %+v", ids[0])
	}

	// Each state works once, from the browser that started it, for 10 minutes.
	_, err = e.finish(t, st)
	is(t, "used twice", err, ErrExternalExpired)
	st = e.start(t, e.link.ID, "/")
	_, err = e.svc.FinishExternal(ctx, "another browser's", url.Values{"state": {st.State}})
	is(t, "another browser", err, ErrExternalExpired)
	_, err = e.finish(t, st)
	is(t, "tried in another browser first", err, ErrExternalExpired)
	if ev := e.lastEvent(); ev.Kind != domain.AuditExternalRefused || ev.Detail != "external_expired" {
		t.Errorf("audit %+v", ev)
	}

	// A state kipitid doesn't know (made up, empty, or too late) isn't audited: anyone can send one.
	n := len(e.repos.Events())
	st = e.start(t, e.link.ID, "/")
	e.clock.Advance(externalFlowTTL)
	_, err = e.finish(t, st)
	is(t, "too late", err, ErrExternalExpired)
	for _, state := range []string{"", "made-up"} {
		_, err = e.svc.FinishExternal(ctx, state, url.Values{"state": {state}})
		is(t, "state "+state, err, ErrExternalExpired)
	}
	if len(e.repos.Events()) != n {
		t.Errorf("audited %v", e.repos.Kinds()[n:])
	}
}

// A provider saying a time to come signed in now; one not saying when counts as long ago as a session lasts, so no
// app's max_age takes it for recent.
func TestExternalAuthTime(t *testing.T) {
	e := newExtEnv(t)
	for at, want := range map[time.Time]time.Time{{}: e.clock.Now().Add(-SessionTTL), e.clock.Now().Add(time.Hour): e.clock.Now()} {
		e.fed.claims = domain.ExternalClaims{Subject: "ana-sub", AuthTime: at}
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
		name   string
		claims domain.ExternalClaims
		link   bool
		want   *domain.Error
	}{
		{"link only", domain.ExternalClaims{Subject: "new", Email: "zoe@home.test", EmailVerified: true}, true, ErrExternalNotLinked},
		{"unverified", domain.ExternalClaims{Subject: "new", Email: "zoe@home.test"}, false, ErrExternalUnverified},
		{"no email", domain.ExternalClaims{Subject: "new", EmailVerified: true}, false, ErrExternalUnverified},
		{"not an email", domain.ExternalClaims{Subject: "new", Email: "zoe", EmailVerified: true}, false, ErrExternalUnverified},
		{"another domain", domain.ExternalClaims{Subject: "new", Email: "zoe@gmail.test", EmailVerified: true}, false, ErrExternalDomain},
		{"a subdomain", domain.ExternalClaims{Subject: "new", Email: "zoe@evil.home.test", EmailVerified: true}, false, ErrExternalDomain},
		{"an account's email at another domain", domain.ExternalClaims{Subject: "new", Email: "Ana@b.c", EmailVerified: true}, false, ErrExternalDomain},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			e.fed.claims = tc.claims
			p := e.make
			if tc.link {
				p = e.link
			}
			_, err := e.finish(t, e.start(t, p.ID, "/"))
			is(t, tc.name, err, tc.want)
			if ev := e.lastEvent(); ev.Kind != domain.AuditExternalRefused || ev.Detail != p.Name+": "+tc.want.Code {
				t.Errorf("audit %+v", ev)
			}
		})
	}
}

func TestExternalCreate(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", Email: "Zoe@Home.test", EmailVerified: true, Name: "Zoé"}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	u, _ := e.repos.GetUserByEmail(ctx, "zoe@home.test")
	if done.User.ID != u.ID || u.Name != "Zoé" || u.PasswordHash != "" || u.IsAdmin() || u.EmailVerifiedAt == nil {
		t.Fatalf("created %+v", u)
	}
	if ev := e.repos.Events()[len(e.repos.Events())-2]; ev.Kind != domain.AuditRegistered || ev.Detail != "Home" {
		t.Errorf("audit %+v", ev)
	}
	// Signing in again finds the account.
	done, err = e.finish(t, e.start(t, e.make.ID, "/"))
	if e.signedIn(t, done, err); done.User.ID != u.ID {
		t.Fatalf("again %+v", done)
	}
	// The email belongs to an account: its owner links the provider from it.
	e.fed.claims = domain.ExternalClaims{Subject: "other", Email: "zoe@home.test", EmailVerified: true}
	_, err = e.finish(t, e.start(t, e.make.ID, "/"))
	is(t, "email taken", err, ErrExternalEmailTaken)

	// Any domain when none is listed.
	open := e.provider(t, e.admin, ProviderInput{Name: "Open", Issuer: "https://open.test", ClientID: "c", ClientSecret: "s", Policy: domain.ExternalCreate})
	e.fed.claims = domain.ExternalClaims{Subject: "x", Email: "x@anywhere.test", EmailVerified: true}
	done, err = e.finish(t, e.start(t, open.ID, "/"))
	e.signedIn(t, done, err)

	// The provider's username, when valid and free; none otherwise.
	for _, c := range []struct{ sub, username, want string }{
		{"u1", " Yan ", "yan"}, {"u2", "yan", ""}, {"u3", "y a n", ""}, {"u4", "admin", ""},
	} {
		e.fed.claims = domain.ExternalClaims{Subject: c.sub, Email: c.sub + "@anywhere.test", EmailVerified: true, Username: c.username}
		done, err = e.finish(t, e.start(t, open.ID, "/"))
		if e.signedIn(t, done, err); done.User.Username != c.want {
			t.Errorf("%q: username %q", c.username, done.User.Username)
		}
	}

	e.repos.Fail["CreateUser"] = true
	e.fed.claims = domain.ExternalClaims{Subject: "y", Email: "y@anywhere.test", EmailVerified: true}
	_, err = e.finish(t, e.start(t, open.ID, "/"))
	is(t, "storage", err, errStorage)
}

// An account with a second factor passes it after the provider, as after a password: only then is it admin.
func TestExternalSecondStep(t *testing.T) {
	e := newExtEnv(t)
	secret, _, _ := e.enroll(t, e.anaToken)
	e.clock.Advance(30 * time.Second)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	_, err := e.finish(t, e.start(t, e.link.ID, "/"))
	var step *SecondStep
	if !errors.As(err, &step) || !slices.Contains(step.Methods, "totp") {
		t.Fatalf("err = %v", err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditSignInPending || ev.Detail != "ext" {
		t.Errorf("audit %+v", ev)
	}
	_, token, err := e.svc.FinishSignIn(ctx, step.Token, Proof{Code: TOTPCode(secret, e.clock.Now())})
	if err != nil {
		t.Fatal(err)
	}
	if _, sess, _ := e.svc.Authenticate(ctx, token); !slices.Equal(sess.AMR, []string{"ext", "otp", "mfa"}) || sess.MFAAt == nil {
		t.Fatalf("session %+v", sess)
	}
}

// An app asking for a fresh sign-in (prompt=login, max_age) makes kipitid ask the provider for the credentials again,
// and refuse a sign-in older than the request.
func TestExternalFresh(t *testing.T) {
	e := newExtEnv(t)
	zero := time.Duration(0)
	e.repos.ext.requests["req1"] = domain.AuthRequest{ID: "req1", MaxAge: &zero, CreatedAt: e.clock.Now()}
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub", AuthTime: e.clock.Now().Add(-2 * time.Minute)}
	st := e.start(t, e.link.ID, "/?authRequest=req1&login=1")
	if !e.fed.flows[0].Fresh {
		t.Fatal("not asked fresh")
	}
	done, err := e.finish(t, st)
	is(t, "stale", err, ErrExternalNotFresh)
	if done.Page != "/?authRequest=req1&login=1" {
		t.Errorf("page %q", done.Page)
	}
	e.fed.claims.AuthTime = time.Time{}
	_, err = e.finish(t, e.start(t, e.link.ID, "/?authRequest=req1&login=1"))
	is(t, "not said", err, ErrExternalNotFresh)
	e.fed.claims.AuthTime = e.clock.Now().Add(-30 * time.Second) // clock skew
	done, err = e.finish(t, e.start(t, e.link.ID, "/?authRequest=req1&login=1"))
	// Signed in again for this request: the session starts now, not at the provider's skewed time before the request.
	if sess := e.signedIn(t, done, err); !sess.CreatedAt.Equal(e.clock.Now()) {
		t.Errorf("fresh session from %v", sess.CreatedAt)
	}
	// Signed in, the browser resumes the app's request.
	if done.Next != "/oidc/login?id=req1" {
		t.Errorf("next %q", done.Next)
	}
}

// Whether the provider must ask again is the app's request's to say, against the browser's session, never the
// browser's.
func TestExternalNeedsFresh(t *testing.T) {
	e := newExtEnv(t)
	minute, hour := time.Minute, time.Hour
	_, sess := e.session(t, e.anaToken)
	e.clock.Advance(10 * time.Minute) // Ana's session is 10 minutes old
	now := e.clock.Now()
	e.repos.ext.requests["any"] = domain.AuthRequest{CreatedAt: now}
	e.repos.ext.requests["login"] = domain.AuthRequest{MaxAge: new(time.Duration), CreatedAt: now}
	e.repos.ext.requests["hour"] = domain.AuthRequest{MaxAge: &hour, CreatedAt: now}
	e.repos.ext.requests["minute"] = domain.AuthRequest{MaxAge: &minute, CreatedAt: now}
	if sess.CreatedAt.After(now.Add(-5 * time.Minute)) {
		t.Fatal("session too recent for the test")
	}
	for _, tc := range []struct {
		page, token string
		fresh       bool
	}{
		{"/", "", false},
		{"/?authRequest=unknown", "", false},
		{"/?authRequest=any", "", false},
		{"/?authRequest=login&login=1", "", true},
		{"/?authRequest=login&login=1", e.anaToken, true},
		{"/?authRequest=hour", e.anaToken, false},
		{"/?authRequest=hour", "", true},
		{"/?authRequest=minute&login=1", e.anaToken, true},
	} {
		e.fed.flows = nil
		if _, err := e.svc.StartExternal(ctx, e.link.ID, tc.page, tc.token); err != nil {
			t.Fatal(err)
		}
		if e.fed.flows[0].Fresh != tc.fresh {
			t.Errorf("%s (signed in %v): fresh %v", tc.page, tc.token != "", !tc.fresh)
		}
	}
	e.repos.Fail["GetAuthRequest"] = true
	_, err := e.svc.StartExternal(ctx, e.link.ID, "/?authRequest=login", "")
	is(t, "storage", err, errStorage)
}

// The page to come back to is a path on kipitid: a sign-in can't be made to land elsewhere.
func TestExternalPage(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	for page, want := range map[string]string{"/": "/", "/?authRequest=a%20b": "/oidc/login?id=a+b", "": "/", "//evil.test": "/",
		"https://evil.test": "/", "/\\evil.test": "/", "/\t/evil.test": "/", "/\x00": "/", "/admin": "/admin"} {
		done, err := e.finish(t, e.start(t, e.link.ID, page))
		if err != nil || done.Next != want {
			t.Errorf("%q: next %q, %v", page, done.Next, err)
		}
	}
}

func TestExternalFailures(t *testing.T) {
	e := newExtEnv(t)
	_, err := e.svc.StartExternal(ctx, "nope", "/", "")
	is(t, "unknown provider", err, domain.ErrNotFound)
	e.fed.down = true
	_, err = e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "down", err, ErrProviderUnavailable)
	e.fed.down = false

	e.fed.err = fmt.Errorf("%w: access_denied", domain.ErrProviderRefused)
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "refused", err, ErrProviderRefused)
	if ev := e.lastEvent(); ev.Kind != domain.AuditExternalRefused || ev.Detail != "Google: provider_refused" {
		t.Errorf("audit %+v", ev)
	}
	e.fed.err = fmt.Errorf("%w: timeout", domain.ErrProviderDown)
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "down at the end", err, ErrProviderUnavailable)
	e.fed.err = nil

	// The provider was removed while the browser was there.
	st := e.start(t, e.make.ID, "/")
	if err := e.svc.RemoveProvider(ctx, e.admin, e.make.ID); err != nil {
		t.Fatal(err)
	}
	_, err = e.finish(t, st)
	is(t, "removed", err, ErrExternalExpired)

	// A secret the key doesn't open (KIPITID_SECRET_KEY changed).
	e.svc.opts.Secrets = otherKey{}
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "other key", err, ErrProviderUnavailable)
	e.svc.opts.Secrets = accountstest.Secrets{}

	// Banned: told only once the provider said who it is.
	if err := e.svc.Ban(ctx, e.admin, e.ana.ID, "spam"); err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "banned", err, ErrBanned)

	e.repos.Fail["GetIdentity"] = true
	_, err = e.finish(t, e.start(t, e.link.ID, "/"))
	is(t, "storage", err, errStorage)
}

// The provider's username, taken here, is left out: the account picks one later.
func TestExternalCreateUsernameTaken(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, Username: e.ana.Username}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	if done.User.Email != "zoe@home.test" || done.User.Username != "" {
		t.Errorf("created %+v", done.User)
	}
}

// An account made with the email while the browser was at the provider keeps it.
func TestExternalCreateRace(t *testing.T) {
	e := newExtEnv(t)
	e.repos.ext.racing = func() {
		e.repos.ext.racing = nil
		if _, err := e.repos.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "zoe@home.test", Username: fresh()}}); err != nil {
			t.Fatal(err)
		}
	}
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true}
	_, err := e.finish(t, e.start(t, e.make.ID, "/"))
	is(t, "email taken meanwhile", err, ErrExternalEmailTaken)
}
