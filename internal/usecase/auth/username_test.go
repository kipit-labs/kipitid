package auth

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func TestUsernameRules(t *testing.T) {
	for _, c := range []struct {
		in, want string
		err      error
	}{
		{"ana", "ana", nil},
		{" Ana.B ", "ana.b", nil},
		{"a_b-c.9", "a_b-c.9", nil},
		{strings.Repeat("a", 32), strings.Repeat("a", 32), nil},
		{"ab", "", ErrInvalidUsername},
		{strings.Repeat("a", 33), "", ErrInvalidUsername},
		{".ana", "", ErrInvalidUsername},
		{"ana-", "", ErrInvalidUsername},
		{"an..a", "", ErrInvalidUsername},
		{"an-_a", "", ErrInvalidUsername},
		{"an a", "", ErrInvalidUsername},
		{"anaé", "", ErrInvalidUsername},
		{"ana@b.c", "", ErrInvalidUsername},
		{"Admin", "", ErrUsernameReserved},
		{"kipitid", "", ErrUsernameReserved},
	} {
		got, err := Username(c.in)
		if got != c.want {
			t.Errorf("%q: %q", c.in, got)
		}
		is(t, c.in, err, c.err)
	}
}

// A username is the account's own pick, checked, audited with the old one; another account's, even a former one,
// is refused.
func TestSetUsername(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	ana.Username = "" // an account from before usernames
	me, err := e.svc.SetUsername(ctx, ana, " Ana ")
	if err != nil || me.Username != "ana" || e.repos.users[ana.ID].Username != "ana" {
		t.Fatalf("set: %+v, %v", me, err)
	}
	last := e.repos.audit[len(e.repos.audit)-1]
	if last.Kind != domain.AuditUsernameChanged || last.Email != "ana@b.c" || last.Detail != "ana" {
		t.Errorf("audit %+v", last)
	}
	n := len(e.repos.audit)
	if _, err := e.svc.SetUsername(ctx, me, "ana"); err != nil {
		t.Errorf("the same again: %v", err)
	}
	if len(e.repos.audit) != n {
		t.Error("an unchanged name audited")
	}
	me, err = e.svc.SetUsername(ctx, me, "anna")
	if err != nil || e.repos.audit[len(e.repos.audit)-1].Detail != "ana → anna" {
		t.Errorf("renamed: %v, %+v", err, e.repos.audit[len(e.repos.audit)-1])
	}
	_, err = e.svc.SetUsername(ctx, admin, "ana")
	is(t, "Ana's old name", err, domain.ErrUsernameTaken)
	_, err = e.svc.SetUsername(ctx, admin, "a")
	is(t, "invalid", err, ErrInvalidUsername)
	e.repos.fail["SetUsername"] = true
	_, err = e.svc.SetUsername(ctx, me, "anne")
	is(t, "storage", err, errStorage)
}
