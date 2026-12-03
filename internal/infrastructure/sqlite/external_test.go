package sqlite

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

func provider(t *testing.T, s *Store, issuer string) domain.ExternalProvider {
	t.Helper()
	p, err := s.CreateProvider(ctx, domain.ExternalProvider{Name: "P " + issuer, Issuer: issuer, ClientID: "c",
		ClientSecret: []byte("sealed"), Policy: domain.ExternalCreate, Domains: []string{"a.test", "b.test"}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviders(t *testing.T) {
	s := newStore(t)
	p := provider(t, s, "https://b.test")
	provider(t, s, "https://a.test")
	if p.ID == "" || p.CreatedAt.IsZero() {
		t.Fatalf("created %+v", p)
	}
	_, err := s.CreateProvider(ctx, domain.ExternalProvider{Name: "again", Issuer: "https://b.test", ClientSecret: []byte("x"), Policy: domain.ExternalLinkOnly})
	is(t, "same issuer", err, domain.ErrConflict)

	got, err := s.GetProvider(ctx, p.ID)
	if err != nil || got.Issuer != p.Issuer || string(got.ClientSecret) != "sealed" || got.Policy != domain.ExternalCreate ||
		!slices.Equal(got.Domains, []string{"a.test", "b.test"}) {
		t.Fatalf("get %+v, %v", got, err)
	}
	list, err := s.ListProviders(ctx)
	if err != nil || len(list) != 2 || list[0].Issuer != "https://a.test" {
		t.Fatalf("list %+v, %v", list, err)
	}
	_, err = s.GetProvider(ctx, "nope")
	is(t, "unknown", err, domain.ErrNotFound)
	if gone, err := s.DeleteProvider(ctx, p.ID); err != nil || gone.ID != p.ID {
		t.Fatalf("delete %+v, %v", gone, err)
	}
	_, err = s.DeleteProvider(ctx, p.ID)
	is(t, "deleted twice", err, domain.ErrNotFound)
}

func TestIdentities(t *testing.T) {
	s := newStore(t)
	provider(t, s, "https://idp.test")
	u := user(t, s, "a@b.c")
	i, err := s.LinkIdentity(ctx, domain.ExternalIdentity{UserID: u.ID, Issuer: "https://idp.test", Subject: "s1", Email: "a@idp.test"})
	if err != nil || i.ID == "" || i.CreatedAt.IsZero() {
		t.Fatalf("link %+v, %v", i, err)
	}
	_, err = s.LinkIdentity(ctx, domain.ExternalIdentity{UserID: user(t, s, "x@b.c").ID, Issuer: "https://idp.test", Subject: "s1"})
	is(t, "linked twice", err, domain.ErrConflict)
	got, err := s.GetIdentity(ctx, "https://idp.test", "s1")
	if err != nil || got.UserID != u.ID || got.LastUsedAt != nil {
		t.Fatalf("get %+v, %v", got, err)
	}
	_, err = s.GetIdentity(ctx, "https://other.test", "s1")
	is(t, "other issuer", err, domain.ErrNotFound)
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if err := s.IdentityUsed(ctx, i.ID, "new@idp.test", at); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListIdentities(ctx, u.ID)
	if err != nil || len(list) != 1 || list[0].Email != "new@idp.test" || list[0].LastUsedAt == nil || !list[0].LastUsedAt.Equal(at) {
		t.Fatalf("list %+v, %v", list, err)
	}
	is(t, "used unknown", s.IdentityUsed(ctx, "nope", "", at), domain.ErrNotFound)
	_, err = s.UnlinkIdentity(ctx, "someone else", i.ID)
	is(t, "unlink another's", err, domain.ErrNotFound)
	// u has a password: the identity isn't the last way in.
	if gone, err := s.UnlinkIdentity(ctx, u.ID, i.ID); err != nil || gone.ID != i.ID {
		t.Fatalf("unlink %+v, %v", gone, err)
	}
}

// An account with no password keeps a way to sign in, whoever unlinks or removes what at the same time.
func TestLastWayToSignIn(t *testing.T) {
	s := newStore(t)
	google, authentik := provider(t, s, "https://google.test"), provider(t, s, "https://authentik.test")
	u, err := s.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: "ana@a.test", Name: "Ana"}},
		domain.ExternalIdentity{Issuer: google.Issuer, Subject: "g1", Email: "ana@a.test"})
	if err != nil || u.ID == "" || u.PasswordHash != "" {
		t.Fatalf("created %+v, %v", u, err)
	}
	_, err = s.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: "ana@a.test"}}, domain.ExternalIdentity{Issuer: google.Issuer, Subject: "g2"})
	is(t, "email taken", err, domain.ErrConflict)
	_, err = s.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: "bo@a.test"}}, domain.ExternalIdentity{Issuer: google.Issuer, Subject: "g1"})
	is(t, "identity linked", err, domain.ErrConflict)
	if _, err := s.GetUserByEmail(ctx, "bo@a.test"); err == nil {
		t.Fatal("the account was made without its identity")
	}

	g, _ := s.GetIdentity(ctx, google.Issuer, "g1")
	_, err = s.UnlinkIdentity(ctx, u.ID, g.ID)
	is(t, "unlink the only way", err, domain.ErrConflict)
	_, err = s.DeleteProvider(ctx, google.ID)
	is(t, "remove the only provider", err, domain.ErrConflict)

	a, err := s.LinkIdentity(ctx, domain.ExternalIdentity{UserID: u.ID, Issuer: authentik.Issuer, Subject: "a1"})
	if err != nil {
		t.Fatal(err)
	}
	// Removed, its identity is dormant: it no longer counts.
	if _, err := s.DeleteProvider(ctx, google.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.UnlinkIdentity(ctx, u.ID, a.ID)
	is(t, "unlink the one left with a provider", err, domain.ErrConflict)
	if _, err := s.UnlinkIdentity(ctx, u.ID, g.ID); err != nil {
		t.Fatalf("unlink the dormant one: %v", err)
	}

	// A passkey is a way in too.
	if _, err := s.CreatePasskey(ctx, domain.Passkey{UserID: u.ID, Name: "phone", CredentialID: "c", Credential: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UnlinkIdentity(ctx, u.ID, a.ID); err != nil {
		t.Fatalf("unlink with a passkey left: %v", err)
	}
}

func TestAcceptInviteWithIdentity(t *testing.T) {
	s := newStore(t)
	provider(t, s, "https://idp.test")
	adm := user(t, s, "admin@b.c", "admin")
	inv, err := s.CreateInvite(ctx, domain.Invite{TokenHash: "h", Email: "new@b.c", CreatedBy: adm.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	other := user(t, s, "o@b.c")
	if _, err := s.LinkIdentity(ctx, domain.ExternalIdentity{UserID: other.ID, Issuer: "https://idp.test", Subject: "taken"}); err != nil {
		t.Fatal(err)
	}
	_, err = s.AcceptExternalInvite(ctx, "h", domain.User{Account: accounts.Account{Name: "New"}}, domain.ExternalIdentity{Issuer: "https://idp.test", Subject: "taken"})
	is(t, "identity linked elsewhere", err, domain.ErrConflict)
	u, err := s.AcceptExternalInvite(ctx, "h", domain.User{Account: accounts.Account{Name: "New"}}, domain.ExternalIdentity{Issuer: "https://idp.test", Subject: "s"})
	if err != nil || u.Email != inv.Email || u.PasswordHash != "" {
		t.Fatalf("accepted %+v, %v", u, err)
	}
	if i, err := s.GetIdentity(ctx, "https://idp.test", "s"); err != nil || i.UserID != u.ID {
		t.Fatalf("identity %+v, %v", i, err)
	}
}

// An identity links only through a provider that exists, in the write itself: one removed while someone signed in
// through it can't leave an account with only a dormant identity.
func TestIdentityNeedsItsProvider(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	gone := domain.ExternalIdentity{Issuer: "https://gone.test", Subject: "s"}
	_, err := s.LinkIdentity(ctx, domain.ExternalIdentity{UserID: u.ID, Issuer: gone.Issuer, Subject: gone.Subject})
	is(t, "link", err, domain.ErrProviderGone)
	_, err = s.LinkFirstIdentity(ctx, domain.ExternalIdentity{UserID: u.ID, Issuer: gone.Issuer, Subject: gone.Subject})
	is(t, "first link", err, domain.ErrProviderGone)
	cursor := latest(t, s)
	_, err = s.CreateExternalUser(ctx, domain.User{Account: accounts.Account{Email: "new@b.c"}}, gone)
	is(t, "create", err, domain.ErrProviderGone)
	if _, err := s.GetUserByEmail(ctx, "new@b.c"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("the account stayed: %v", err)
	}
	// Its user.upserted went with it: the apps never hear of an account that isn't.
	got, _ := since(t, s, cursor)
	expect(t, "refused create", got)
	adm := user(t, s, "admin@b.c", "admin")
	if _, err := s.CreateInvite(ctx, domain.Invite{TokenHash: "h", Email: "inv@b.c", CreatedBy: adm.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	_, err = s.AcceptExternalInvite(ctx, "h", domain.User{Account: accounts.Account{Name: "New"}}, gone)
	is(t, "invite", err, domain.ErrProviderGone)
	if _, err := s.AcceptInvite(ctx, "h", domain.User{Account: accounts.Account{Name: "New", PasswordHash: "x"}}); err != nil {
		t.Fatalf("the invite was spent: %v", err)
	}
	if _, err := s.GetIdentity(ctx, gone.Issuer, gone.Subject); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("identity stored: %v", err)
	}
}

func TestSessionConfirmed(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	if err := s.CreateSession(ctx, domain.Session{ID: "a", TokenHash: "a-hash", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSession(ctx, "a-hash"); got.ConfirmedAt != nil {
		t.Fatalf("confirmed at first: %+v", got)
	}
	at := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if err := s.SetSessionConfirmed(ctx, "a-hash", at); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetSession(ctx, "a-hash"); got.ConfirmedAt == nil || !got.ConfirmedAt.Equal(at) {
		t.Fatalf("confirmed %+v", got)
	}
	is(t, "unknown session", s.SetSessionConfirmed(ctx, "nope", at), domain.ErrNotFound)
}

func TestProviderSignInOff(t *testing.T) {
	s := newStore(t)
	p := provider(t, s, "https://a.test")
	if p.SignInOff {
		t.Fatal("off from the start")
	}
	got, err := s.SetProviderSignIn(ctx, p.ID, true)
	if err != nil || !got.SignInOff || got.Name != p.Name {
		t.Fatalf("off: %+v, %v", got, err)
	}
	if got, _ := s.GetProvider(ctx, p.ID); !got.SignInOff {
		t.Errorf("stored %+v", got)
	}
	if got, _ := s.SetProviderSignIn(ctx, p.ID, false); got.SignInOff {
		t.Errorf("on: %+v", got)
	}
	_, err = s.SetProviderSignIn(ctx, "nope", true)
	is(t, "unknown", err, domain.ErrNotFound)
}
