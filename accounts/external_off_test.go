package accounts_test

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// Sign-in turned off at a provider: its identities stay linked, but no flow there starts or ends, until it is turned
// on again.
func TestProviderSignInOff(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	begun := e.start(t, e.link.ID, "/")
	off := e.link
	off.SignInOff = true
	e.repos.PutProvider(off)

	_, err := e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "start", err, accounts.ErrProviderSignInOff)
	_, sess := e.session(t, e.anaToken)
	_, err = e.svc.StartLink(ctx, e.ana, sess, e.link.ID, pw)
	is(t, "link", err, accounts.ErrProviderSignInOff)
	_, err = e.finish(t, begun)
	is(t, "begun before", err, accounts.ErrProviderSignInOff)
	if ev := e.lastEvent(); ev.Kind != accounts.AuditExternalRefused || ev.Detail != "Google: provider_sign_in_off" {
		t.Errorf("audit %+v", ev)
	}
	// Still linked, though it can't confirm.
	if ids, _ := e.svc.Identities(ctx, e.ana); len(ids.Identities) != 1 || ids.Identities[0].Provider != "Google" || ids.Identities[0].ProviderID != "" {
		t.Errorf("identities %+v", ids)
	}

	e.repos.PutProvider(e.link)
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)
}

// Unlinking signs the account out everywhere else: a session that came through the identity goes with it.
func TestUnlinkSignsOutOthers(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "ana-sub"}
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)
	_, sess := e.session(t, e.anaToken)
	ids, _ := e.svc.Identities(ctx, e.ana)
	if err := e.svc.Unlink(ctx, e.ana, sess, ids.Identities[0].ID, pw); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authenticate(ctx, done.Session); err == nil {
		t.Error("the provider's session is still signed in")
	}
	e.session(t, e.anaToken)
}

// What the store failing does to the flows: a failure that loses nothing (listing the providers, noting an identity
// used) only logs; one that would is the error.
func TestExternalStorageFails(t *testing.T) {
	ana := accounts.Identity{Subject: "ana-sub"}
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, e *extEnv) error
	}{
		{"CreateSession", func(t *testing.T, e *extEnv) error {
			e.fed.Identity = ana
			_, err := e.finish(t, e.start(t, e.link.ID, "/"))
			return err
		}},
		{"GetSession", func(t *testing.T, e *extEnv) error {
			_, sess := e.session(t, e.anaToken)
			st, err := e.svc.StartLink(ctx, e.ana, sess, e.make.ID, pw)
			if err != nil {
				t.Fatal(err)
			}
			e.repos.Fail["GetSession"] = true
			_, err = e.finish(t, st)
			return err
		}},
		{"SetSessionConfirmed", func(t *testing.T, e *extEnv) error {
			zoe, sess, _ := e.zoe(t)
			e.repos.Fail["SetSessionConfirmed"] = true
			return e.confirm(t, zoe, sess, e.make, "zoe-sub")
		}},
		{"GetIdentity", func(t *testing.T, e *extEnv) error {
			zoe, sess, _ := e.zoe(t)
			e.repos.Fail["GetIdentity"] = true
			return e.confirm(t, zoe, sess, e.make, "zoe-sub")
		}},
		{"DeleteUserSessions", func(t *testing.T, e *extEnv) error {
			_, sess := e.session(t, e.anaToken)
			ids, _ := e.svc.Identities(ctx, e.ana)
			e.repos.Fail["DeleteUserSessions"] = true
			return e.svc.Unlink(ctx, e.ana, sess, ids.Identities[0].ID, pw)
		}},
		{"UnlinkIdentity", func(t *testing.T, e *extEnv) error {
			_, sess := e.session(t, e.anaToken)
			ids, _ := e.svc.Identities(ctx, e.ana)
			e.repos.Fail["UnlinkIdentity"] = true
			return e.svc.Unlink(ctx, e.ana, sess, ids.Identities[0].ID, pw)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			if tc.name != "GetSession" && tc.name != "GetIdentity" && tc.name != "UnlinkIdentity" && tc.name != "DeleteUserSessions" {
				e.repos.Fail[tc.name] = true
			}
			is(t, tc.name, tc.run(t, e), errStorage)
		})
	}

	e := newExtEnv(t)
	e.repos.Fail["ListProviders"] = true
	e.repos.Fail["IdentityUsed"] = true
	if ids, err := e.svc.Identities(ctx, e.ana); err != nil || ids.Identities[0].Provider != idp {
		t.Errorf("identities %+v, %v", ids, err)
	}
	e.fed.Identity = ana
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)
}

// A provider's name longer than the app takes is cut, not refused.
func TestExternalLongName(t *testing.T) {
	e := newExtEnv(t)
	e.fed.Identity = accounts.Identity{Subject: "long", Email: "long@home.test", EmailVerified: true, Name: strings.Repeat("é", accounts.MaxName+5)}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	if n := []rune(done.User.Name); len(n) != accounts.MaxName {
		t.Errorf("name of %d", len(n))
	}
}
