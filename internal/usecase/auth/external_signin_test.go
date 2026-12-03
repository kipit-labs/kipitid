package auth

import (
	"net/url"
	"testing"
	"time"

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

// session is the live session of token.
func (e *env) session(t *testing.T, token string) (domain.User, domain.Session) {
	t.Helper()
	u, sess, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	return u, sess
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

// An app asking for a fresh sign-in (prompt=login, max_age) makes kipitid ask the provider for the credentials again,
// and refuse a sign-in older than the request.
func TestExternalFresh(t *testing.T) {
	e := newExtEnv(t)
	zero := time.Duration(0)
	e.repos.requests["req1"] = domain.AuthRequest{ID: "req1", MaxAge: &zero, CreatedAt: e.clock.Now()}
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
	e.repos.requests["any"] = domain.AuthRequest{CreatedAt: now}
	e.repos.requests["login"] = domain.AuthRequest{MaxAge: new(time.Duration), CreatedAt: now}
	e.repos.requests["hour"] = domain.AuthRequest{MaxAge: &hour, CreatedAt: now}
	e.repos.requests["minute"] = domain.AuthRequest{MaxAge: &minute, CreatedAt: now}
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
