package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

var ctx = context.Background()

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "kipitid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func is(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

func user(t *testing.T, s *Store, email string, groups ...string) domain.User {
	t.Helper()
	u, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: email, Name: email, PasswordHash: "h", Groups: groups}})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestUsers(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c", "admin")
	if u.ID == "" || u.Unit != domain.UnitKg || u.Visibility != "friends" || u.CreatedAt.IsZero() || !u.IsAdmin() {
		t.Fatalf("created user = %+v", u)
	}
	_, err := s.CreateUser(ctx, domain.User{Account: accounts.Account{Email: "a@b.c", PasswordHash: "h"}})
	is(t, "duplicate email", err, domain.ErrConflict)
	u.Name, u.Language, u.Unit, u.Visibility = "Al", "fr", domain.UnitLb, "public"
	if err := s.UpdateProfile(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdatePassword(ctx, u.ID, "h2"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetUserByEmail(ctx, "a@b.c")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Al" || got.Language != "fr" || got.Unit != domain.UnitLb || got.Visibility != "public" ||
		got.PasswordHash != "h2" || !got.IsAdmin() || !got.CreatedAt.Equal(u.CreatedAt) {
		t.Fatalf("read back %+v, want %+v", got, u)
	}
	if n, _ := s.CountUsers(ctx); n != 1 {
		t.Fatalf("CountUsers = %d, want 1", n)
	}
	_, err = s.GetUser(ctx, "nope")
	is(t, "unknown", err, domain.ErrNotFound)
	is(t, "update unknown", s.UpdateProfile(ctx, domain.User{Account: accounts.Account{ID: "nope"}}), domain.ErrNotFound)
	is(t, "password of unknown", s.UpdatePassword(ctx, "nope", "h"), domain.ErrNotFound)
}

func TestGroupsBansAndList(t *testing.T) {
	s := newStore(t)
	bo := user(t, s, "bo@b.c")
	ana := user(t, s, "ana@b.c")
	user(t, s, "zed@b.c", "admin") // so Bo isn't the last admin when he leaves
	if err := s.SetGroup(ctx, bo.ID, "admin", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGroup(ctx, bo.ID, "admin", true); err != nil {
		t.Fatalf("added twice: %v", err)
	}
	is(t, "unknown user", s.SetGroup(ctx, "nope", "admin", true), domain.ErrNotFound)
	at := time.Now()
	if err := s.SetBan(ctx, ana.ID, &at, "spam"); err != nil {
		t.Fatal(err)
	}
	us, err := s.ListUsers(ctx)
	if err != nil || len(us) != 3 || us[0].ID != ana.ID || !us[1].IsAdmin() {
		t.Fatalf("users = %+v, %v", us, err)
	}
	if us[0].BannedAt == nil || us[0].BanReason != "spam" || us[0].Groups == nil {
		t.Errorf("banned = %+v", us[0])
	}
	if us[0].LastSignInAt != nil {
		t.Errorf("never signed in: %v", us[0].LastSignInAt)
	}
	if err := s.SetBan(ctx, ana.ID, nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SetGroup(ctx, bo.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetUser(ctx, ana.ID); got.BannedAt != nil || got.BanReason != "" {
		t.Errorf("unbanned = %+v", got)
	}
	if got, _ := s.GetUser(ctx, bo.ID); got.IsAdmin() {
		t.Errorf("still admin: %+v", got)
	}
	is(t, "ban unknown", s.SetBan(ctx, "nope", nil, ""), domain.ErrNotFound)
}

// The last admin stays: demoting, deleting or banning them is refused by the statement that would do it, so two
// admins acting at once can't leave none; nor can a banned account become admin.
func TestLastAdmin(t *testing.T) {
	s := newStore(t)
	ana := user(t, s, "ana@b.c", "admin")
	bo := user(t, s, "bo@b.c", "admin")
	cy := user(t, s, "cy@b.c")
	at := time.Now()
	is(t, "ban an admin", s.SetBan(ctx, bo.ID, &at, "x"), domain.ErrConflict)
	if err := s.SetGroup(ctx, bo.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	is(t, "demote the last admin", s.SetGroup(ctx, ana.ID, "admin", false), domain.ErrConflict)
	is(t, "delete the last admin", s.DeleteUser(ctx, ana.ID), domain.ErrConflict)
	if got, _ := s.GetUser(ctx, ana.ID); !got.IsAdmin() {
		t.Errorf("ana = %+v", got)
	}
	if err := s.SetBan(ctx, cy.ID, &at, "x"); err != nil {
		t.Fatal(err)
	}
	is(t, "make a banned account admin", s.SetGroup(ctx, cy.ID, "admin", true), domain.ErrConflict)
	if got, _ := s.GetUser(ctx, cy.ID); got.IsAdmin() {
		t.Errorf("cy = %+v", got)
	}
	if err := s.SetGroup(ctx, bo.ID, "admin", false); err != nil {
		t.Errorf("leaving a group one isn't in: %v", err)
	}
	if err := s.DeleteUser(ctx, bo.ID); err != nil {
		t.Errorf("delete a member: %v", err)
	}
	is(t, "delete unknown", s.DeleteUser(ctx, "nope"), domain.ErrNotFound)
}

// Deleting an account takes its groups, sessions, invites and reset links; the audit log stays.
func TestDeleteUser(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	_ = s.CreateSession(ctx, domain.Session{ID: "s1", TokenHash: "t1", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)})
	_, _ = s.CreateInvite(ctx, domain.Invite{TokenHash: "i1", Email: "x@b.c", CreatedBy: u.ID, ExpiresAt: time.Now().Add(time.Hour)})
	_ = s.ReplaceReset(ctx, domain.PasswordReset{TokenHash: "r1", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)})
	_ = s.Record(ctx, domain.AuditEvent{Kind: domain.AuditSignIn, Email: u.Email, At: time.Now()})
	if err := s.DeleteUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	is(t, "twice", s.DeleteUser(ctx, u.ID), domain.ErrNotFound)
	for table, n := range map[string]int{"user_groups": 0, "sessions": 0, "invites": 0, "password_resets": 0, "audit_events": 1} {
		got, err := s.db.NewSelect().Table(table).Count(ctx)
		if err != nil || got != n {
			t.Errorf("%s: %d rows, want %d (%v)", table, got, n, err)
		}
	}
	// Its email can sign up again.
	user(t, s, "a@b.c")
}

// An invite works only while whoever made it is an admin and not banned.
func TestInviteNeedsAnAdmin(t *testing.T) {
	s := newStore(t)
	user(t, s, "zed@b.c", "admin")
	bo := user(t, s, "bo@b.c", "admin")
	for _, h := range []string{"one", "two"} {
		_, _ = s.CreateInvite(ctx, domain.Invite{TokenHash: h, Email: h + "@b.c", CreatedBy: bo.ID, ExpiresAt: time.Now().Add(time.Hour)})
	}
	if _, err := s.AcceptInvite(ctx, "one", domain.User{Account: accounts.Account{PasswordHash: "h"}}); err != nil {
		t.Fatal(err)
	}
	if i, err := s.GetInvite(ctx, "two"); err != nil || i.Email != "two@b.c" {
		t.Fatalf("get = %+v, %v", i, err)
	}
	if err := s.SetGroup(ctx, bo.ID, "admin", false); err != nil {
		t.Fatal(err)
	}
	_, err := s.AcceptInvite(ctx, "two", domain.User{Account: accounts.Account{PasswordHash: "h"}})
	is(t, "maker no longer admin", err, domain.ErrNotFound)
	_, err = s.GetInvite(ctx, "two")
	is(t, "get, maker no longer admin", err, domain.ErrNotFound)
}

// The users list says when each account last signed in, from the audit log: only the events that sign it in count.
func TestLastSignIn(t *testing.T) {
	s := newStore(t)
	ana, bo := user(t, s, "ana@b.c"), user(t, s, "bo@b.c")
	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	for i, e := range []domain.AuditEvent{
		{Kind: domain.AuditInviteAccepted, Email: "ana@b.c"},
		{Kind: domain.AuditSignIn, Email: "ana@b.c"},
		{Kind: domain.AuditSignInFailed, Email: "ana@b.c"},
		{Kind: domain.AuditPasswordChanged, Email: "ana@b.c"},
		{Kind: domain.AuditSignInFailed, Email: "bo@b.c"},
	} {
		e.At = t0.Add(time.Duration(i) * time.Minute)
		if err := s.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	us, err := s.ListUsers(ctx)
	if err != nil || len(us) != 2 || us[0].ID != ana.ID || us[1].ID != bo.ID {
		t.Fatalf("users = %+v, %v", us, err)
	}
	if at := us[0].LastSignInAt; at == nil || !at.Equal(t0.Add(time.Minute)) {
		t.Errorf("ana signed in at %v, want %v", at, t0.Add(time.Minute))
	}
	if us[1].LastSignInAt != nil {
		t.Errorf("bo never signed in: %v", us[1].LastSignInAt)
	}
}

func TestSessions(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	t0 := time.Now().Add(-time.Hour)
	for i, h := range []string{"phone", "laptop", "old"} {
		exp := time.Now().Add(time.Hour)
		if h == "old" {
			exp = time.Now().Add(-time.Minute)
		}
		used := t0.Add(time.Duration(i) * time.Minute)
		if err := s.CreateSession(ctx, domain.Session{ID: h, TokenHash: h + "-hash", UserID: u.ID, UserAgent: "UA", IP: "192.0.2.1",
			CreatedAt: t0, LastUsedAt: used, ExpiresAt: exp}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.GetSession(ctx, "phone-hash")
	if err != nil || got.ID != "phone" || got.UserID != u.ID || got.UserAgent != "UA" || got.IP != "192.0.2.1" || !got.CreatedAt.Equal(ts(t0)) {
		t.Fatalf("session = %+v, %v", got, err)
	}
	_, err = s.GetSession(ctx, "old-hash")
	is(t, "expired", err, domain.ErrNotFound)
	if got, err := s.GetSessionByID(ctx, "laptop"); err != nil || got.TokenHash != "laptop-hash" {
		t.Errorf("by id = %+v, %v", got, err)
	}
	for _, id := range []string{"old", "nope"} {
		_, err = s.GetSessionByID(ctx, id)
		is(t, "by id: "+id, err, domain.ErrNotFound)
	}
	if err := s.TouchSession(ctx, "phone-hash", time.Now(), "198.51.100.7"); err != nil {
		t.Fatal(err)
	}
	is(t, "touch unknown", s.TouchSession(ctx, "nope", time.Now(), ""), domain.ErrNotFound)
	list, err := s.ListSessions(ctx, u.ID)
	if err != nil || len(list) != 2 || list[0].ID != "phone" || list[0].IP != "198.51.100.7" || list[1].ID != "laptop" {
		t.Fatalf("list = %+v, %v", list, err)
	}
	is(t, "someone else's", s.DeleteSessionByID(ctx, "other", "phone"), domain.ErrNotFound)
	if err := s.DeleteSessionByID(ctx, u.ID, "phone"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(ctx, domain.Session{ID: "tablet", TokenHash: "tablet-hash", UserID: u.ID, ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteUserSessions(ctx, u.ID, "tablet-hash"); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.ListSessions(ctx, u.ID); len(list) != 1 || list[0].ID != "tablet" {
		t.Errorf("after deleting the others: %+v", list)
	}
	if err := s.DeleteSession(ctx, "tablet-hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteExpiredSessions(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.db.NewSelect().Table("sessions").Count(ctx); n != 0 {
		t.Errorf("%d sessions left", n)
	}
}

func TestInvites(t *testing.T) {
	s := newStore(t)
	admin := user(t, s, "admin@b.c", "admin")
	inv, err := s.CreateInvite(ctx, domain.Invite{TokenHash: "live", Email: "ana@b.c", CreatedBy: admin.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil || inv.ID == "" || inv.CreatedAt.IsZero() {
		t.Fatalf("invite = %+v, %v", inv, err)
	}
	_, _ = s.CreateInvite(ctx, domain.Invite{TokenHash: "old", Email: "old@b.c", CreatedBy: admin.ID, ExpiresAt: time.Now().Add(-time.Hour)})
	later, _ := s.CreateInvite(ctx, domain.Invite{TokenHash: "later", Email: "bo@b.c", CreatedBy: admin.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if list, _ := s.ListInvites(ctx); len(list) != 2 || list[0].ID != later.ID {
		t.Fatalf("invites = %+v", list)
	}
	ana, err := s.AcceptInvite(ctx, "live", domain.User{Account: accounts.Account{Name: "Ana", PasswordHash: "h", Groups: []string{"admin"}}})
	if err != nil || ana.Email != "ana@b.c" || ana.IsAdmin() || ana.EmailVerifiedAt != nil {
		t.Fatalf("accepted = %+v, %v", ana, err)
	}
	if err := s.MarkInviteEmailed(ctx, later.ID); err != nil {
		t.Fatal(err)
	}
	is(t, "mark an unknown invite", s.MarkInviteEmailed(ctx, "nope"), domain.ErrNotFound)
	bo, err := s.AcceptInvite(ctx, "later", domain.User{Account: accounts.Account{Name: "Bo", PasswordHash: "h"}})
	if err != nil || bo.EmailVerifiedAt == nil {
		t.Fatalf("an emailed invite, accepted = %+v, %v", bo, err)
	}
	if got, err := s.GetUser(ctx, bo.ID); err != nil || got.EmailVerifiedAt == nil || !got.EmailVerifiedAt.Equal(*bo.EmailVerifiedAt) {
		t.Errorf("stored = %+v, %v", got, err)
	}
	_, err = s.AcceptInvite(ctx, "live", domain.User{Account: accounts.Account{Name: "Eve", PasswordHash: "h"}})
	is(t, "twice", err, domain.ErrNotFound)
	_, err = s.AcceptInvite(ctx, "old", domain.User{Account: accounts.Account{PasswordHash: "h"}})
	is(t, "expired", err, domain.ErrNotFound)
	for _, h := range []string{"live", "later", "old", "nope"} {
		_, err = s.GetInvite(ctx, h)
		is(t, "get "+h, err, domain.ErrNotFound)
	}
	open, _ := s.CreateInvite(ctx, domain.Invite{TokenHash: "open", Email: "cy@b.c", CreatedBy: admin.ID, ExpiresAt: time.Now().Add(time.Hour)})
	if got, err := s.GetInvite(ctx, "open"); err != nil || got.ID != open.ID || got.Email != "cy@b.c" || got.CreatedBy != admin.ID {
		t.Fatalf("get = %+v, %v", got, err)
	}
	for _, want := range []bool{true, false} {
		if first, err := s.OpenInvite(ctx, open.ID); first != want || err != nil {
			t.Errorf("open = %v, %v; want %v", first, err, want)
		}
	}
	if first, err := s.OpenInvite(ctx, "nope"); first || err != nil {
		t.Errorf("open unknown = %v, %v", first, err)
	}
	dup, _ := s.CreateInvite(ctx, domain.Invite{TokenHash: "dup", Email: "ana@b.c", CreatedBy: admin.ID, ExpiresAt: time.Now().Add(time.Hour)})
	_, err = s.AcceptInvite(ctx, "dup", domain.User{Account: accounts.Account{PasswordHash: "h"}})
	is(t, "email taken", err, domain.ErrConflict)
	if list, _ := s.ListInvites(ctx); len(list) != 2 { // dup and open
		t.Errorf("a failed accept used its invite: %+v", list)
	}
	if got, err := s.DeleteInvite(ctx, dup.ID); err != nil || got.Email != dup.Email {
		t.Fatal(err)
	}
	_, err = s.DeleteInvite(ctx, dup.ID)
	is(t, "delete twice", err, domain.ErrNotFound)
}

func TestResets(t *testing.T) {
	s := newStore(t)
	u := user(t, s, "a@b.c")
	_, err := s.GetReset(ctx, u.ID)
	is(t, "none", err, domain.ErrNotFound)
	created := time.Now()
	_ = s.ReplaceReset(ctx, domain.PasswordReset{TokenHash: "first", UserID: u.ID, CreatedAt: created, ExpiresAt: time.Now().Add(time.Hour)})
	_ = s.ReplaceReset(ctx, domain.PasswordReset{TokenHash: "second", UserID: u.ID, CreatedAt: created, ExpiresAt: time.Now().Add(time.Hour), Recovery: true})
	if r, err := s.GetReset(ctx, u.ID); err != nil || r.TokenHash != "second" || !r.CreatedAt.Equal(ts(created)) {
		t.Fatalf("reset = %+v, %v", r, err)
	}
	_, err = s.ConsumeReset(ctx, "first")
	is(t, "replaced", err, domain.ErrNotFound)
	if r, err := s.FindReset(ctx, "second"); err != nil || r.UserID != u.ID || !r.Recovery {
		t.Fatalf("find = %+v, %v", r, err)
	}
	_, err = s.FindReset(ctx, "first")
	is(t, "find the replaced", err, domain.ErrNotFound)
	r, err := s.ConsumeReset(ctx, "second")
	if err != nil || r.UserID != u.ID {
		t.Fatalf("consume = %+v, %v", r, err)
	}
	_, err = s.ConsumeReset(ctx, "second")
	is(t, "twice", err, domain.ErrNotFound)
	_ = s.ReplaceReset(ctx, domain.PasswordReset{TokenHash: "old", UserID: u.ID, CreatedAt: created, ExpiresAt: time.Now().Add(-time.Minute)})
	_, err = s.FindReset(ctx, "old")
	is(t, "find the expired", err, domain.ErrNotFound)
	_, err = s.ConsumeReset(ctx, "old")
	is(t, "expired", err, domain.ErrNotFound)
	_ = s.ReplaceReset(ctx, domain.PasswordReset{TokenHash: "third", UserID: u.ID, CreatedAt: created, ExpiresAt: time.Now().Add(time.Hour)})
	if err := s.DeleteResets(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetReset(ctx, u.ID)
	is(t, "deleted", err, domain.ErrNotFound)
}

// A new password clears the failures it answers, not the wrong codes: whoever has the password can't buy more guesses.
func TestFailuresAfterNewPassword(t *testing.T) {
	s := newStore(t)
	t0 := time.Now().Add(-time.Hour)
	for i, k := range []domain.AuditKind{domain.AuditMFAFailed, domain.AuditPasswordCheckFailed, domain.AuditPasswordReset,
		domain.AuditPasswordChanged, domain.AuditMFAFailed, domain.AuditPasswordCheckFailed} {
		if err := s.Record(ctx, domain.AuditEvent{Kind: k, Email: "a@b.c", At: t0.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	for kind, want := range map[domain.AuditKind]int{domain.AuditMFAFailed: 2, domain.AuditPasswordCheckFailed: 1} {
		if n, err := s.Failures(ctx, kind, "a@b.c", "", t0.Add(-time.Minute)); err != nil || n != want {
			t.Errorf("%s: %d, %v, want %d", kind, n, err, want)
		}
	}
}

func TestAudit(t *testing.T) {
	s := newStore(t)
	t0 := time.Now().Add(-time.Hour)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	events := []domain.AuditEvent{
		{Kind: domain.AuditSignInFailed, Email: "a@b.c", At: at(0)},
		{Kind: domain.AuditSignInFailed, Email: "a@b.c", At: at(10)},
		{Kind: domain.AuditSignIn, Email: "a@b.c", At: at(20)},
		{Kind: domain.AuditSignInFailed, Email: "a@b.c", At: at(30), IP: "192.0.2.1", Net: "192.0.2.1", UserAgent: "UA"},
		{Kind: domain.AuditSignInFailed, Email: "a@b.c", At: at(40), IP: "2001:db8::1", Net: "2001:db8::/64"},
		{Kind: domain.AuditSignInFailed, Email: "b@b.c", At: at(40)},
		{Kind: domain.AuditPasswordCheckFailed, Email: "a@b.c", At: at(45)},
		{Kind: domain.AuditBanned, Email: "b@b.c", Actor: "a@b.c", Detail: "spam", At: at(50)},
	}
	for _, e := range events {
		if err := s.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		kind       domain.AuditKind
		email, net string
		since      time.Time
		want       int
	}{
		{domain.AuditSignInFailed, "a@b.c", "", at(-1), 2}, // back to the sign-in only
		{domain.AuditSignInFailed, "a@b.c", "", at(35), 1},
		{domain.AuditSignInFailed, "a@b.c", "192.0.2.1", at(-1), 1},
		{domain.AuditSignInFailed, "a@b.c", "2001:db8::/64", at(-1), 1},
		{domain.AuditSignInFailed, "a@b.c", "198.51.100.1", at(-1), 0},
		{domain.AuditPasswordCheckFailed, "a@b.c", "", at(-1), 1},
		{domain.AuditSignInFailed, "b@b.c", "", at(-1), 1},
		{domain.AuditSignInFailed, "c@b.c", "", at(-1), 0},
	} {
		if n, err := s.Failures(ctx, c.kind, c.email, c.net, c.since); err != nil || n != c.want {
			t.Errorf("Failures(%s, %s, %q, %v) = %d, %v, want %d", c.kind, c.email, c.net, c.since, n, err, c.want)
		}
	}
	page, err := s.ListAudit(ctx, domain.AuditFilter{}, "", 5)
	if err != nil || len(page) != 5 || page[0].Kind != domain.AuditBanned || page[0].Detail != "spam" || page[0].Actor != "a@b.c" {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if page[4].IP != "192.0.2.1" || page[4].UserAgent != "UA" || !page[4].At.Equal(ts(at(30))) {
		t.Errorf("event = %+v", page[4])
	}
	rest, _ := s.ListAudit(ctx, domain.AuditFilter{}, page[4].ID, 5)
	if len(rest) != 3 || rest[2].Kind != domain.AuditSignInFailed {
		t.Errorf("rest = %+v", rest)
	}
}
