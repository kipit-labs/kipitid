package sqlite

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// A username is its account's for good: another account can't take it, even once renamed away or deleted, and its
// owner takes it back. A rename is a user.upserted for the apps.
func TestUsernames(t *testing.T) {
	s := newStore(t)
	ana, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "ana@b.c", Name: "Ana", PasswordHash: "h", Username: "ana"}})
	if err != nil || ana.Username != "ana" {
		t.Fatalf("ana = %+v, %v", ana, err)
	}
	_, err = s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "ana2@b.c", PasswordHash: "h", Username: "ana"}})
	is(t, "made with a name taken", err, domain.ErrUsernameTaken)
	if _, err := s.GetUserByEmail(ctx, "ana2@b.c"); err == nil {
		t.Error("the account was made anyway")
	}
	bo := user(t, s, "bo@b.c")
	if got, _ := s.GetUser(ctx, bo.ID); got.Username != "" {
		t.Errorf("no name yet: %q", got.Username)
	}
	is(t, "Bo takes Ana's", s.SetUsername(ctx, bo.ID, "ana"), domain.ErrUsernameTaken)

	seq, _ := s.LatestSeq(ctx)
	if err := s.SetUsername(ctx, ana.ID, "anna"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, ana.ID); got.Username != "anna" {
		t.Errorf("renamed: %q", got.Username)
	}
	if ch, err := s.Changes(ctx, seq, 10); err != nil || len(ch.Events) != 1 || ch.Events[0].Kind != domain.EventUserUpserted ||
		ch.Events[0].UserID != ana.ID {
		t.Errorf("rename events %+v, %v", ch.Events, err)
	}
	is(t, "Bo takes Ana's old name", s.SetUsername(ctx, bo.ID, "ana"), domain.ErrUsernameTaken)
	if err := s.SetUsername(ctx, ana.ID, "ana"); err != nil {
		t.Errorf("Ana takes hers back: %v", err)
	}
	if err := s.SetUsername(ctx, bo.ID, "bo"); err != nil {
		t.Fatal(err)
	}
	is(t, "a deleted account", s.SetUsername(ctx, "nope", "zed"), domain.ErrNotFound)

	if err := s.DeleteUser(ctx, ana.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ana", "anna"} {
		is(t, "a deleted account's "+name, s.SetUsername(ctx, bo.ID, name), domain.ErrUsernameTaken)
	}
	if got, _ := s.GetUser(ctx, bo.ID); got.Username != "bo" {
		t.Errorf("a refused rename changed Bo's: %q", got.Username)
	}
}

// An account made with a passkey keeps the ID the passkey holds; others get a new one.
func TestCreateUserKeepsID(t *testing.T) {
	s := newStore(t)
	u, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{ID: "01JPASSKEYMADEID0000000000", Email: "a@b.c"}})
	if err != nil || u.ID != "01JPASSKEYMADEID0000000000" {
		t.Fatalf("created %+v, %v", u, err)
	}
	if got, err := s.GetUser(ctx, u.ID); err != nil || got.Email != "a@b.c" {
		t.Errorf("got %+v, %v", got, err)
	}
	if v := user(t, s, "b@b.c"); v.ID == "" || v.ID == u.ID {
		t.Errorf("a new ID: %q", v.ID)
	}
}
