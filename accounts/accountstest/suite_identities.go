package accountstest

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

func ident[U any](fx Fixture[U], subject, email string) accounts.ExternalIdentity {
	return accounts.ExternalIdentity{Issuer: fx.Issuer, Subject: subject, Email: email}
}

func getIdentity[U any](t *testing.T, fx Fixture[U], subject string) accounts.ExternalIdentity {
	t.Helper()
	i, err := fx.Repo.GetIdentity(ctx, fx.Issuer, subject)
	if err != nil {
		t.Fatalf("GetIdentity(%s) = %v", subject, err)
	}
	return i
}

func runIdentities[U any](t *testing.T, fx Fixture[U]) {
	bo := create(t, fx, "bo@example.com", "Bo")
	ana := create(t, fx, "ana@example.com", "Ana")

	// An account made by a provider has no password and no groups, whatever it was given; it keeps owing kipitid a
	// link, through every getter.
	u := newUser(fx, "cy@example.com", "Cy", "cy", accounts.GroupAdmin)
	fx.Account(&u).LinkOwed = true
	created, err := fx.Repo.CreateExternalUser(ctx, u, ident(fx, "s-cy", "cy@idp.example"))
	cy := *fx.Account(&created)
	if err != nil || cy.ID == "" || cy.PasswordHash != "" || len(cy.Groups) != 0 || cy.Username != "cy" || !cy.LinkOwed {
		t.Fatalf("CreateExternalUser = %+v, %v", cy, err)
	}
	if got := get(t, fx, cy.ID); got.PasswordHash != "" || len(got.Groups) != 0 || got.Email != "cy@example.com" || !got.LinkOwed {
		t.Errorf("stored external user = %+v", got)
	}
	byEmail, err := fx.Repo.GetUserByEmail(ctx, "cy@example.com")
	list, lerr := fx.Repo.ListUsers(ctx)
	i := slices.IndexFunc(list, func(u U) bool { return fx.Account(&u).ID == cy.ID })
	if err != nil || lerr != nil || i < 0 || !fx.Account(&byEmail).LinkOwed || !fx.Account(&list[i]).LinkOwed {
		t.Errorf("LinkOwed through GetUserByEmail and ListUsers: %v, %v", err, lerr)
	}
	if i := getIdentity(t, fx, "s-cy"); i.ID == "" || i.UserID != cy.ID || i.Email != "cy@idp.example" || i.CreatedAt.IsZero() || i.LastUsedAt != nil {
		t.Errorf("GetIdentity = %+v", i)
	}
	_, err = fx.Repo.CreateExternalUser(ctx, newUser(fx, "di@example.com", "Di", ""), ident(fx, "s-cy", ""))
	is(t, "CreateExternalUser with a linked identity", err, accounts.ErrConflict)
	_, err = fx.Repo.GetUserByEmail(ctx, "di@example.com")
	is(t, "the account of a refused CreateExternalUser", err, accounts.ErrNotFound)
	_, err = fx.Repo.CreateExternalUser(ctx, newUser(fx, "bo@example.com", "Bo", ""), ident(fx, "s-other", ""))
	is(t, "CreateExternalUser with a taken email", err, accounts.ErrConflict)
	_, err = fx.Repo.CreateExternalUser(ctx, newUser(fx, "ed@example.com", "Ed", "cy"), ident(fx, "s-ed", ""))
	is(t, "CreateExternalUser with a taken username", err, accounts.ErrUsernameTaken)
	_, err = fx.Repo.GetIdentity(ctx, fx.Issuer, "s-other")
	is(t, "the identity of a refused CreateExternalUser", err, accounts.ErrNotFound)

	first, err := fx.Repo.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-bo", Email: "bo@idp.example"})
	if err != nil || first.ID == "" || first.UserID != bo.ID || first.CreatedAt.IsZero() {
		t.Fatalf("LinkIdentity = %+v, %v", first, err)
	}
	_, err = fx.Repo.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: ana.ID, Issuer: fx.Issuer, Subject: "s-bo"})
	is(t, "LinkIdentity of a linked identity", err, accounts.ErrConflict)
	second, err := fx.Repo.LinkIdentity(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-bo2"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.LinkFirstIdentity(ctx, accounts.ExternalIdentity{UserID: bo.ID, Issuer: fx.Issuer, Subject: "s-bo3"})
	is(t, "LinkFirstIdentity of an account linked at the issuer", err, accounts.ErrConflict)
	_, err = fx.Repo.LinkFirstIdentity(ctx, accounts.ExternalIdentity{UserID: ana.ID, Issuer: fx.Issuer, Subject: "s-bo"})
	is(t, "LinkFirstIdentity of a linked identity", err, accounts.ErrConflict)
	if list, err := fx.Repo.ListIdentities(ctx, bo.ID); err != nil || len(list) != 2 || list[0].ID != first.ID || list[1].ID != second.ID || list[0].Subject != "s-bo" {
		t.Errorf("ListIdentities isn't the account's, oldest first: %+v, %v", list, err)
	}
	if list, err := fx.Repo.ListIdentities(ctx, ana.ID); err != nil || len(list) != 0 {
		t.Errorf("ListIdentities of none = %+v, %v", list, err)
	}
	if i, err := fx.Repo.LinkFirstIdentity(ctx, accounts.ExternalIdentity{UserID: ana.ID, Issuer: fx.Issuer, Subject: "s-ana"}); err != nil || i.ID == "" || i.UserID != ana.ID {
		t.Errorf("LinkFirstIdentity = %+v, %v", i, err)
	}
	_, err = fx.Repo.GetIdentity(ctx, fx.Issuer, "nobody")
	is(t, "GetIdentity of nobody", err, accounts.ErrNotFound)
	_, err = fx.Repo.GetIdentity(ctx, "https://other.example", "s-bo")
	is(t, "GetIdentity at another issuer", err, accounts.ErrNotFound)

	now := time.Now().UTC().Truncate(time.Second)
	if err := fx.Repo.IdentityUsed(ctx, first.ID, "bo@new.example", now); err != nil {
		t.Fatal(err)
	}
	if i := getIdentity(t, fx, "s-bo"); i.Email != "bo@new.example" || i.LastUsedAt == nil || !i.LastUsedAt.Equal(now) {
		t.Errorf("after IdentityUsed = %+v", i)
	}

	// An account keeps a way in: cy has only its identity.
	_, err = fx.Repo.UnlinkIdentity(ctx, cy.ID, getIdentity(t, fx, "s-cy").ID)
	is(t, "unlinking the last way in", err, accounts.ErrConflict)
	getIdentity(t, fx, "s-cy")
	_, err = fx.Repo.UnlinkIdentity(ctx, ana.ID, first.ID)
	is(t, "unlinking someone else's identity", err, accounts.ErrNotFound)
	if got, err := fx.Repo.UnlinkIdentity(ctx, bo.ID, first.ID); err != nil || got.ID != first.ID || got.Subject != "s-bo" {
		t.Errorf("UnlinkIdentity = %+v, %v", got, err)
	}
	_, err = fx.Repo.GetIdentity(ctx, fx.Issuer, "s-bo")
	is(t, "an unlinked identity", err, accounts.ErrNotFound)

	runExternalInvite(t, fx, create(t, fx, "al@example.com", "Al", accounts.GroupAdmin))
}

func runExternalInvite[U any](t *testing.T, fx Fixture[U], by accounts.Account) {
	now := time.Now().UTC().Truncate(time.Second)
	if _, err := fx.Repo.CreateInvite(ctx, accounts.Invite{TokenHash: accounts.HashToken("inv"), Email: "fi@example.com", CreatedBy: by.ID, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	var given U
	fx.Account(&given).Name, fx.Account(&given).Groups = "Fi", []string{accounts.GroupAdmin}
	_, err := fx.Repo.AcceptExternalInvite(ctx, accounts.HashToken("inv"), given, ident(fx, "s-cy", ""))
	is(t, "AcceptExternalInvite with a linked identity", err, accounts.ErrConflict)
	created, err := fx.Repo.AcceptExternalInvite(ctx, accounts.HashToken("inv"), given, ident(fx, "s-fi", "fi@idp.example"))
	fi := *fx.Account(&created)
	if err != nil || fi.Email != "fi@example.com" || fi.Name != "Fi" || fi.PasswordHash != "" || len(fi.Groups) != 0 {
		t.Fatalf("AcceptExternalInvite = %+v, %v", fi, err)
	}
	if i := getIdentity(t, fx, "s-fi"); i.UserID != fi.ID {
		t.Errorf("the invite's identity = %+v", i)
	}
	_, err = fx.Repo.AcceptExternalInvite(ctx, accounts.HashToken("inv"), given, ident(fx, "s-fi2", ""))
	is(t, "an accepted invite", err, accounts.ErrNotFound)
}

// runProviderSessions checks what a session keeps of a provider's sign-in, and its confirmation.
func runProviderSessions[U any](t *testing.T, fx Fixture[U]) {
	bo := create(t, fx, "bo@example.com", "Bo")
	now := time.Now().UTC().Truncate(time.Second)
	s := newSession(fx, bo.ID, "ext", now, now.Add(time.Hour))
	s.AMR, s.IDToken, s.SID, s.Admin = []string{"ext"}, "id-token", "sid-1", true
	if err := fx.Repo.CreateSession(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.CreateSession(ctx, newSession(fx, bo.ID, "plain", now.Add(-time.Minute), now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	check := func(what string, got accounts.Session) {
		t.Helper()
		if got.IDToken != "id-token" || got.SID != "sid-1" || !got.Admin || !slices.Equal(got.AMR, []string{"ext"}) || !got.CreatedAt.Equal(now) {
			t.Errorf("%s = %+v", what, got)
		}
	}
	got, err := fx.Repo.GetSession(ctx, accounts.HashToken("ext"))
	if err != nil {
		t.Fatal(err)
	}
	check("GetSession", got)
	if list, err := fx.Repo.ListSessions(ctx, bo.ID); err != nil || len(list) != 2 {
		t.Fatalf("ListSessions = %+v, %v", list, err)
	} else {
		check("ListSessions", list[0])
		if list[1].IDToken != "" || list[1].SID != "" || list[1].Admin {
			t.Errorf("a password's session = %+v", list[1])
		}
	}
	if got.ConfirmedAt != nil {
		t.Errorf("a new session's ConfirmedAt = %v", got.ConfirmedAt)
	}
	if err := fx.Repo.SetSessionConfirmed(ctx, accounts.HashToken("ext"), now); err != nil {
		t.Fatal(err)
	}
	if got, _ := fx.Repo.GetSession(ctx, accounts.HashToken("ext")); got.ConfirmedAt == nil || !got.ConfirmedAt.Equal(now) {
		t.Errorf("after SetSessionConfirmed = %v", got.ConfirmedAt)
	}
}
