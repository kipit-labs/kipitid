package auth

import (
	"testing"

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

// The providers unreadable hide the sign-in buttons only: the page still shows, and a sign-in started still ends.
func TestExternalStorageFails(t *testing.T) {
	e := newExtEnv(t)
	e.repos.Fail["ListProviders"] = true
	if st, err := e.svc.AuthState(ctx, ""); err != nil || len(st.Providers) != 0 {
		t.Errorf("state %+v, %v", st, err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	done, err := e.finish(t, e.start(t, e.link.ID, "/"))
	e.signedIn(t, done, err)
}
