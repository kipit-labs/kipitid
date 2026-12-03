package auth

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts/accountstest"
	"github.com/kipit-labs/kipitid/internal/domain"
)

const idp = "https://idp.test"

func google() ProviderInput {
	return ProviderInput{Name: "Google", Issuer: "https://accounts.google.test", ClientID: "kipitid", ClientSecret: "s3cret"}
}

func (e *env) provider(t *testing.T, admin domain.User, in ProviderInput) domain.ExternalProvider {
	t.Helper()
	p, err := e.svc.AddProvider(ctx, admin, in)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAddProvider(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.AddProvider(ctx, ana, google())
	is(t, "member", err, ErrNotAdmin)
	_, err = e.svc.Providers(ctx, ana)
	is(t, "member lists", err, ErrNotAdmin)
	is(t, "member removes", e.svc.RemoveProvider(ctx, ana, "x"), ErrNotAdmin)

	for _, tc := range []struct {
		name   string
		change func(*ProviderInput)
		want   error
	}{
		{"no name", func(in *ProviderInput) { in.Name = " " }, ErrProviderName},
		{"a long name", func(in *ProviderInput) { in.Name = strings.Repeat("é", maxProviderName+1) }, ErrProviderName},
		{"not a URL", func(in *ProviderInput) { in.Issuer = "accounts.google.test" }, ErrProviderIssuer},
		{"http", func(in *ProviderInput) { in.Issuer = "http://accounts.google.test" }, ErrProviderIssuer},
		{"a query", func(in *ProviderInput) { in.Issuer = "https://idp.test/?x=1" }, ErrProviderIssuer},
		{"a fragment", func(in *ProviderInput) { in.Issuer = "https://idp.test/#x" }, ErrProviderIssuer},
		{"a user", func(in *ProviderInput) { in.Issuer = "https://me@idp.test" }, ErrProviderIssuer},
		{"a long issuer", func(in *ProviderInput) { in.Issuer = "https://idp.test/" + strings.Repeat("a", 512) }, ErrProviderIssuer},
		{"no client ID", func(in *ProviderInput) { in.ClientID = "" }, ErrProviderClient},
		{"no secret", func(in *ProviderInput) { in.ClientSecret = " " }, ErrProviderClient},
		{"a long secret", func(in *ProviderInput) { in.ClientSecret = strings.Repeat("s", 1025) }, ErrProviderClient},
		{"an unknown policy", func(in *ProviderInput) { in.Policy = "anyone" }, ErrProviderPolicy},
		{"a bad domain", func(in *ProviderInput) { in.Policy, in.Domains = domain.ExternalCreate, []string{"a b"} }, ErrProviderDomains},
		{"an email as domain", func(in *ProviderInput) { in.Policy, in.Domains = domain.ExternalCreate, []string{"me@a.test"} }, ErrProviderDomains},
		{"too many domains", func(in *ProviderInput) {
			in.Policy, in.Domains = domain.ExternalCreate, nil
			for i := range maxDomains + 1 {
				in.Domains = append(in.Domains, fmt.Sprintf("d%d.test", i))
			}
		}, ErrProviderDomains},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := google()
			tc.change(&in)
			_, err := e.svc.AddProvider(ctx, admin, in)
			is(t, tc.name, err, tc.want)
		})
	}

	e.fed.down = true
	_, err = e.svc.AddProvider(ctx, admin, google())
	is(t, "issuer unreachable", err, ErrProviderUnavailable)
	e.fed.down = false

	// The secret is stored sealed or not at all.
	e.svc.opts.Secrets = sealFails{}
	_, err = e.svc.AddProvider(ctx, admin, google())
	is(t, "seal fails", err, errSeal)
	e.svc.opts.Secrets = accountstest.Secrets{}

	p := e.provider(t, admin, ProviderInput{Name: " Authentik ", Issuer: "https://auth.home.test/application/o/kipitid/", ClientID: " id ",
		ClientSecret: " s3cret ", Policy: domain.ExternalCreate, Domains: []string{" Home.Test ", "@family.test", "home.test", ""}})
	if p.Name != "Authentik" || p.ClientID != "id" || p.Policy != domain.ExternalCreate || !slices.Equal(p.Domains, []string{"home.test", "family.test"}) ||
		string(p.ClientSecret) != "sealed:s3cret" {
		t.Fatalf("added %+v", p)
	}
	// Link only is the default, and takes no domains.
	g := e.provider(t, admin, ProviderInput{Name: "Google", Issuer: "http://localhost:9000", ClientID: "id", ClientSecret: "s", Domains: []string{"a.test"}})
	if g.Policy != domain.ExternalLinkOnly || len(g.Domains) != 0 {
		t.Fatalf("default policy %+v", g)
	}
	_, err = e.svc.AddProvider(ctx, admin, ProviderInput{Name: "Again", Issuer: p.Issuer, ClientID: "id", ClientSecret: "s"})
	is(t, "issuer taken", err, ErrProviderTaken)

	list, err := e.svc.Providers(ctx, admin)
	if err != nil || len(list) != 2 {
		t.Fatalf("list %+v, %v", list, err)
	}
	st, _ := e.svc.AuthState(ctx, "")
	if !slices.Equal(st.Providers, []ProviderButton{{ID: p.ID, Name: "Authentik"}, {ID: g.ID, Name: "Google"}}) {
		t.Errorf("sign-in buttons %+v", st.Providers)
	}

	is(t, "remove unknown", e.svc.RemoveProvider(ctx, admin, "nope"), domain.ErrNotFound)
	if err := e.svc.RemoveProvider(ctx, admin, g.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.repos.Events()[len(e.repos.Events())-1]; got.Kind != domain.AuditProviderRemoved || got.Actor != admin.Email || got.Detail != "Google" {
		t.Errorf("audit %+v", got)
	}
	if !slices.Contains(e.repos.Kinds(), domain.AuditProviderAdded) {
		t.Errorf("audit %v", e.repos.Kinds())
	}

	e.repos.Fail["CreateProvider"] = true
	_, err = e.svc.AddProvider(ctx, admin, google())
	is(t, "storage", err, errStorage)
}

// Client secrets are sealed with KIPITID_SECRET_KEY: without it, no provider can be added.
func TestProvidersNeedKey(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	e.svc.opts.Secrets = nil
	_, err := e.svc.AddProvider(ctx, admin, google())
	is(t, "no key", err, ErrProvidersNeedKey)
}

// Removing a provider through which an account alone signs in would lock it out.
func TestRemoveProviderInUse(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	p := e.provider(t, admin, ProviderInput{Name: "Home", Issuer: idp, ClientID: "id", ClientSecret: "s", Policy: domain.ExternalCreate})
	e.fed.claims = domain.ExternalClaims{Subject: "z", Email: "zoe@b.c", EmailVerified: true}
	if _, err := e.finish(t, e.start(t, p.ID, "/")); err != nil {
		t.Fatal(err)
	}
	is(t, "in use", e.svc.RemoveProvider(ctx, admin, p.ID), ErrProviderInUse)
}

// Providers added, then the key gone: no buttons, and a sign-in (started before, or now) is unavailable, not a crash.
func TestProvidersWithoutKey(t *testing.T) {
	e := newExtEnv(t)
	st := e.start(t, e.link.ID, "/")
	e.svc.opts.Secrets = nil
	if state, err := e.svc.AuthState(ctx, ""); err != nil || len(state.Providers) != 0 {
		t.Fatalf("state %+v, %v", state, err)
	}
	_, err := e.svc.StartExternal(ctx, e.link.ID, "/", "")
	is(t, "start", err, ErrProviderUnavailable)
	e.fed.claims = domain.ExternalClaims{Subject: "ana-sub"}
	_, err = e.finish(t, st)
	is(t, "finish", err, ErrProviderUnavailable)
}

var errSeal = errors.New("seal fails")

type sealFails struct{ accountstest.Secrets }

func (sealFails) Seal([]byte) ([]byte, error) { return nil, errSeal }
