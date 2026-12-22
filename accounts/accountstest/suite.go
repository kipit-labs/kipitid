package accountstest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// Fixture is an empty store under test, how to reach the Account in its user type, and an issuer it takes identities
// of (a store of outside providers has one of that issuer).
type Fixture[U any] struct {
	Repo    accounts.Repo[U]
	Account func(*U) *accounts.Account
	Issuer  string
	// NewID makes an id the store takes, for the accounts and sessions the contract names itself (a store keyed by
	// uuid: uuid.NewString); random hex when nil.
	NewID func() string
}

func (fx Fixture[U]) id() string {
	if fx.NewID != nil {
		return fx.NewID()
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run checks what every accounts.Repo must do. newRepo returns an empty store for each subtest. Times are relative to
// time.Now, which the store compares expiries with.
func Run[U any](t *testing.T, newRepo func(t *testing.T) Fixture[U]) {
	t.Run("users", func(t *testing.T) { runUsers(t, newRepo(t)) })
	t.Run("email change", func(t *testing.T) { runSetEmail(t, newRepo(t)) })
	t.Run("every getter", func(t *testing.T) { runGetters(t, newRepo(t)) })
	t.Run("admins", func(t *testing.T) { runAdmins(t, newRepo(t)) })
	t.Run("last admin, concurrently", func(t *testing.T) { runLastAdminRace(t, newRepo(t), ownAdmins) })
	t.Run("last own admin", func(t *testing.T) { runLastOwnAdmin(t, newRepo(t)) })
	t.Run("last own admin, concurrently", func(t *testing.T) { runLastAdminRace(t, newRepo(t), besideProvider) })
	t.Run("last of the provider's admins, concurrently", func(t *testing.T) { runLastAdminRace(t, newRepo(t), providerAdmins) })
	t.Run("sessions", func(t *testing.T) { runSessions(t, newRepo(t)) })
	t.Run("invites", func(t *testing.T) { runInvites(t, newRepo(t)) })
	t.Run("links", func(t *testing.T) { runLinks(t, newRepo(t)) })
	t.Run("audit", func(t *testing.T) { runAudit(t, newRepo(t)) })
	t.Run("second factors", func(t *testing.T) { runMFA(t, newRepo(t)) })
	t.Run("identities", func(t *testing.T) { runIdentities(t, newRepo(t)) })
	t.Run("first identity, concurrently", func(t *testing.T) { runLinkFirstRace(t, newRepo(t)) })
	t.Run("provider admin", func(t *testing.T) { runProviderAdmin(t, newRepo(t)) })
	t.Run("owed link", func(t *testing.T) { runLinkOwed(t, newRepo(t)) })
	t.Run("provider sessions", func(t *testing.T) { runProviderSessions(t, newRepo(t)) })
}

var ctx = context.Background()

func newUser[U any](fx Fixture[U], email, name, username string, groups ...string) U {
	var u U
	a := fx.Account(&u)
	a.Email, a.Name, a.Username, a.PasswordHash, a.Groups = email, name, username, "hash-"+name, groups
	return u
}

func create[U any](t *testing.T, fx Fixture[U], email, name string, groups ...string) accounts.Account {
	t.Helper()
	return stored(t, fx, newUser(fx, email, name, "", groups...))
}

// stored creates u and returns its Account as created.
func stored[U any](t *testing.T, fx Fixture[U], u U) accounts.Account {
	t.Helper()
	u, err := fx.Repo.CreateUser(ctx, u)
	if err != nil {
		t.Fatalf("CreateUser(%s) = %v", fx.Account(&u).Email, err)
	}
	return *fx.Account(&u)
}

func get[U any](t *testing.T, fx Fixture[U], id string) accounts.Account {
	t.Helper()
	u, err := fx.Repo.GetUser(ctx, id)
	if err != nil {
		t.Fatalf("GetUser(%s) = %v", id, err)
	}
	return *fx.Account(&u)
}

func is(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("%s: err = %v, want %v", what, err, want)
	}
}

func runUsers[U any](t *testing.T, fx Fixture[U]) {
	if n, err := fx.Repo.CountUsers(ctx); err != nil || n != 0 {
		t.Fatalf("CountUsers of none = %d, %v", n, err)
	}
	bo := create(t, fx, "bo@example.com", "Bo")
	ana := create(t, fx, "ana@example.com", "ana")
	if bo.ID == "" || bo.ID == ana.ID || bo.CreatedAt.IsZero() || bo.Groups == nil {
		t.Fatalf("created = %+v, %+v", bo, ana)
	}
	var given U
	givenID := fx.id()
	fx.Account(&given).ID, fx.Account(&given).Email = givenID, "cy@example.com"
	if u, err := fx.Repo.CreateUser(ctx, given); err != nil || fx.Account(&u).ID != givenID {
		t.Errorf("CreateUser with an ID = %+v, %v", fx.Account(&u), err)
	}
	if n, err := fx.Repo.CountUsers(ctx); err != nil || n != 3 {
		t.Errorf("CountUsers = %d, %v", n, err)
	}
	_, err := fx.Repo.CreateUser(ctx, newUser(fx, "bo@example.com", "Other Bo", ""))
	is(t, "a taken email", err, accounts.ErrConflict)
	if got := get(t, fx, bo.ID); got.Email != "bo@example.com" || got.Name != "Bo" || got.PasswordHash != "hash-Bo" || got.MFA {
		t.Errorf("GetUser = %+v", got)
	}
	if u, err := fx.Repo.GetUserByEmail(ctx, "ana@example.com"); err != nil || fx.Account(&u).ID != ana.ID {
		t.Errorf("GetUserByEmail = %+v, %v", fx.Account(&u), err)
	}
	_, err = fx.Repo.GetUser(ctx, "nobody")
	is(t, "GetUser of nobody", err, accounts.ErrNotFound)
	_, err = fx.Repo.GetUserByEmail(ctx, "nobody@example.com")
	is(t, "GetUserByEmail of nobody", err, accounts.ErrNotFound)

	if err := fx.Repo.UpdatePassword(ctx, bo.ID, "new-hash"); err != nil || get(t, fx, bo.ID).PasswordHash != "new-hash" {
		t.Errorf("UpdatePassword = %v", err)
	}
	list, err := fx.Repo.ListUsers(ctx)
	if err != nil || len(list) != 3 || fx.Account(&list[1]).ID != ana.ID || fx.Account(&list[2]).ID != bo.ID {
		t.Errorf("ListUsers isn't by name, whatever the case: %d, %v", len(list), err)
	}

	// A username is for good: another account never gets it, even once its owner moved on or left.
	named, err := fx.Repo.CreateUser(ctx, newUser(fx, "di@example.com", "Di", "di"))
	if err != nil || fx.Account(&named).Username != "di" {
		t.Fatalf("CreateUser with a username = %+v, %v", fx.Account(&named), err)
	}
	_, err = fx.Repo.CreateUser(ctx, newUser(fx, "eve@example.com", "Eve", "di"))
	is(t, "a taken username", err, accounts.ErrUsernameTaken)
	is(t, "ErrUsernameTaken is a conflict", accounts.ErrUsernameTaken, accounts.ErrConflict)
	if err := fx.Repo.SetUsername(ctx, fx.Account(&named).ID, "dido"); err != nil || get(t, fx, fx.Account(&named).ID).Username != "dido" {
		t.Errorf("SetUsername = %v", err)
	}
	is(t, "a username once had", fx.Repo.SetUsername(ctx, bo.ID, "di"), accounts.ErrUsernameTaken)
	if err := fx.Repo.SetUsername(ctx, bo.ID, "bo"); err != nil {
		t.Errorf("SetUsername to a free name = %v", err)
	}

	if err := fx.Repo.DeleteUser(ctx, bo.ID); err != nil {
		t.Fatalf("DeleteUser = %v", err)
	}
	_, err = fx.Repo.GetUser(ctx, bo.ID)
	is(t, "a deleted account", err, accounts.ErrNotFound)
	is(t, "a deleted account's username", fx.Repo.SetUsername(ctx, ana.ID, "bo"), accounts.ErrUsernameTaken)
}

func runAdmins[U any](t *testing.T, fx Fixture[U]) {
	al := create(t, fx, "al@example.com", "Al", accounts.GroupAdmin)
	bo := create(t, fx, "bo@example.com", "Bo")
	if !al.IsAdmin() || bo.IsAdmin() {
		t.Fatalf("groups at creation = %v, %v", al.Groups, bo.Groups)
	}
	// The last admin stays, whatever the order the writes come in.
	is(t, "the last admin leaving the group", fx.Repo.SetGroup(ctx, al.ID, accounts.GroupAdmin, false), accounts.ErrConflict)
	is(t, "the last admin deleted", fx.Repo.DeleteUser(ctx, al.ID), accounts.ErrConflict)
	if err := fx.Repo.SetGroup(ctx, bo.ID, accounts.GroupAdmin, true); err != nil || !get(t, fx, bo.ID).IsAdmin() {
		t.Fatalf("SetGroup = %v", err)
	}
	if err := fx.Repo.SetGroup(ctx, bo.ID, accounts.GroupAdmin, true); err != nil {
		t.Errorf("SetGroup twice = %v", err)
	}
	is(t, "banning an admin", fx.Repo.SetBan(ctx, bo.ID, ptr(time.Now()), "spam"), accounts.ErrConflict)
	if err := fx.Repo.SetGroup(ctx, al.ID, accounts.GroupAdmin, false); err != nil || get(t, fx, al.ID).IsAdmin() {
		t.Errorf("an admin leaving, another one left = %v", err)
	}

	at := time.Now().UTC().Truncate(time.Second)
	if err := fx.Repo.SetBan(ctx, al.ID, &at, "spam"); err != nil {
		t.Fatalf("SetBan = %v", err)
	}
	if got := get(t, fx, al.ID); got.BannedAt == nil || !got.BannedAt.Equal(at) || got.BanReason != "spam" {
		t.Errorf("banned = %v, %q", got.BannedAt, got.BanReason)
	}
	is(t, "a banned account into a group", fx.Repo.SetGroup(ctx, al.ID, accounts.GroupAdmin, true), accounts.ErrConflict)
	if err := fx.Repo.SetBan(ctx, al.ID, nil, ""); err != nil || get(t, fx, al.ID).BannedAt != nil {
		t.Errorf("lifting the ban = %v", err)
	}
	if err := fx.Repo.DeleteUser(ctx, al.ID); err != nil {
		t.Errorf("deleting a member = %v", err)
	}
	is(t, "deleting nobody", fx.Repo.DeleteUser(ctx, al.ID), accounts.ErrNotFound)
}

func ptr[T any](v T) *T { return &v }

func newSession[U any](fx Fixture[U], userID, token string, lastUsed, expires time.Time) accounts.Session {
	return accounts.Session{ID: fx.id(), TokenHash: accounts.HashToken(token), UserID: userID, UserAgent: "Firefox",
		IP: "192.0.2.1", CreatedAt: lastUsed, LastUsedAt: lastUsed, ExpiresAt: expires, AMR: []string{"pwd"}}
}

func runSessions[U any](t *testing.T, fx Fixture[U]) {
	bo := create(t, fx, "bo@example.com", "Bo")
	ana := create(t, fx, "ana@example.com", "Ana")
	now := time.Now().UTC().Truncate(time.Second)
	old := newSession(fx, bo.ID, "old", now.Add(-time.Hour), now.Add(time.Hour))
	newest := newSession(fx, bo.ID, "new", now.Add(-time.Minute), now.Add(time.Hour))
	for _, s := range []accounts.Session{
		old, newest,
		newSession(fx, bo.ID, "expired", now.Add(-2*time.Hour), now.Add(-time.Second)),
		newSession(fx, ana.ID, "ana", now, now.Add(time.Hour)),
	} {
		if err := fx.Repo.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession = %v", err)
		}
	}
	got, err := fx.Repo.GetSession(ctx, accounts.HashToken("old"))
	if err != nil || got.UserID != bo.ID || got.ID != old.ID || got.UserAgent != "Firefox" || !slices.Equal(got.AMR, []string{"pwd"}) || got.MFAAt != nil {
		t.Errorf("GetSession = %+v, %v", got, err)
	}
	_, err = fx.Repo.GetSession(ctx, accounts.HashToken("expired"))
	is(t, "an expired session", err, accounts.ErrNotFound)
	if list, err := fx.Repo.ListSessions(ctx, bo.ID); err != nil || len(list) != 2 || list[0].ID != newest.ID {
		t.Errorf("ListSessions = %+v, %v", list, err)
	}
	if err := fx.Repo.TouchSession(ctx, accounts.HashToken("old"), now, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	if got, _ := fx.Repo.GetSession(ctx, accounts.HashToken("old")); !got.LastUsedAt.Equal(now) || got.IP != "192.0.2.9" {
		t.Errorf("touched = %v from %s", got.LastUsedAt, got.IP)
	}
	if err := fx.Repo.SetSessionMFA(ctx, accounts.HashToken("old"), []string{"pwd", "otp", "mfa"}, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := fx.Repo.GetSession(ctx, accounts.HashToken("old")); got.MFAAt == nil || !got.MFAAt.Equal(now) || !slices.Equal(got.AMR, []string{"pwd", "otp", "mfa"}) {
		t.Errorf("after SetSessionMFA = %v, %v", got.AMR, got.MFAAt)
	}

	is(t, "someone else's session by ID", fx.Repo.DeleteSessionByID(ctx, ana.ID, old.ID), accounts.ErrNotFound)
	if err := fx.Repo.DeleteSessionByID(ctx, bo.ID, old.ID); err != nil {
		t.Errorf("DeleteSessionByID = %v", err)
	}
	third := newSession(fx, bo.ID, "third", now, now.Add(time.Hour))
	if err := fx.Repo.CreateSession(ctx, third); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.DeleteUserSessions(ctx, bo.ID, accounts.HashToken("third")); err != nil {
		t.Fatal(err)
	}
	if list, _ := fx.Repo.ListSessions(ctx, bo.ID); len(list) != 1 || list[0].ID != third.ID {
		t.Errorf("after DeleteUserSessions keeping one = %+v", list)
	}
	if err := fx.Repo.DeleteUserSessions(ctx, bo.ID, ""); err != nil {
		t.Fatal(err)
	}
	if list, _ := fx.Repo.ListSessions(ctx, bo.ID); len(list) != 0 {
		t.Errorf("after DeleteUserSessions = %+v", list)
	}
	if err := fx.Repo.DeleteExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.ExpireSession(ctx, accounts.HashToken("ana")); err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.GetSession(ctx, accounts.HashToken("ana"))
	is(t, "an expired-on-purpose session", err, accounts.ErrNotFound)
	if err := fx.Repo.CreateSession(ctx, newSession(fx, ana.ID, "last", now, now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.DeleteSession(ctx, accounts.HashToken("last")); err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.GetSession(ctx, accounts.HashToken("last"))
	is(t, "a signed-out session", err, accounts.ErrNotFound)

	// An account's sessions go with it.
	if err := fx.Repo.CreateSession(ctx, newSession(fx, ana.ID, "gone", now, now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	if err := fx.Repo.DeleteUser(ctx, ana.ID); err != nil {
		t.Fatal(err)
	}
	_, err = fx.Repo.GetSession(ctx, accounts.HashToken("gone"))
	is(t, "a deleted account's session", err, accounts.ErrNotFound)
}
