package auth

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// An admin turns sign-in off at a provider: its identities stay linked, but no flow there starts or ends, until it is
// turned on again.
func TestProviderSignInOff(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	is(t, "member", e.svc.SetProviderSignIn(ctx, e.ana, e.link.ID, false), ErrNotAdmin)
	is(t, "unknown", e.svc.SetProviderSignIn(ctx, e.admin, "nope", false), domain.ErrNotFound)

	begun := e.start(t, e.link.ID, "/")
	if err := e.svc.SetProviderSignIn(ctx, e.admin, e.link.ID, false); err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditProviderSignInOff || ev.Actor != e.admin.Email || ev.Detail != "Google" {
		t.Errorf("audit %+v", ev)
	}
	if ps, _ := e.svc.Providers(ctx, e.admin); !ps[0].SignInOff || ps[1].SignInOff {
		t.Errorf("providers %+v", ps)
	}
	if st, _ := e.svc.AuthState(ctx, ""); len(st.Providers) != 1 || st.Providers[0].ID != e.make.ID {
		t.Errorf("sign-in buttons %+v", st.Providers)
	}
	_, err := e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "start", err, ErrProviderSignInOff)
	_, sess := e.session(t, e.anaToken)
	_, err = e.svc.StartLink(ctx, e.ana, sess, e.link.ID, pw)
	is(t, "link", err, ErrProviderSignInOff)
	_, err = e.finish(t, begun)
	is(t, "begun before", err, ErrProviderSignInOff)
	if ev := e.lastEvent(); ev.Kind != domain.AuditExternalRefused || ev.Detail != "Google: provider_sign_in_off" {
		t.Errorf("audit %+v", ev)
	}
	// Still linked, though it can't confirm.
	if ids, _ := e.svc.Identities(ctx, e.ana); len(ids.Identities) != 1 || ids.Identities[0].Provider != "Google" || ids.Identities[0].ProviderID != "" {
		t.Errorf("identities %+v", ids)
	}

	if err := e.svc.SetProviderSignIn(ctx, e.admin, e.link.ID, true); err != nil {
		t.Fatal(err)
	}
	if ev := e.lastEvent(); ev.Kind != domain.AuditProviderSignInOn || ev.Detail != "Google" {
		t.Errorf("audit %+v", ev)
	}
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)

	e.repos.Fail["SetProviderSignIn"] = true
	is(t, "storage", e.svc.SetProviderSignIn(ctx, e.admin, e.link.ID, false), errStorage)
}

// Unlinking signs the account out everywhere else: a session that came through the identity goes with it.
func TestUnlinkSignsOutOthers(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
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

// What the store failing does to the flows: a failure that loses nothing (listing the buttons, noting an identity
// used) only logs; one that would is the error.
func TestExternalStorageFails(t *testing.T) {
	ana := domain.ExternalClaims{Subject: "ana-sub"}
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, e *extEnv) error
	}{
		{"CreateSession", func(t *testing.T, e *extEnv) error {
			e.fed.claims = ana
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
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			if tc.name != "GetSession" && tc.name != "GetIdentity" {
				e.repos.Fail[tc.name] = true
			}
			is(t, tc.name, tc.run(t, e), errStorage)
		})
	}

	e := newExtEnv(t)
	e.repos.Fail["ListProviders"] = true
	e.repos.Fail["IdentityUsed"] = true
	if st, err := e.svc.AuthState(ctx, ""); err != nil || len(st.Providers) != 0 {
		t.Errorf("state %+v, %v", st, err)
	}
	if ids, err := e.svc.Identities(ctx, e.ana); err != nil || ids.Identities[0].Provider != idp {
		t.Errorf("identities %+v, %v", ids, err)
	}
	e.fed.claims = ana
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)
}

// A provider's name longer than kipitid takes is cut, not refused.
func TestExternalLongName(t *testing.T) {
	e := newExtEnv(t)
	e.fed.claims = domain.ExternalClaims{Subject: "long", Email: "long@home.test", EmailVerified: true, Name: strings.Repeat("é", accounts.MaxName+5)}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	e.signedIn(t, done, err)
	if n := []rune(done.User.Name); len(n) != accounts.MaxName {
		t.Errorf("name of %d", len(n))
	}
}
