package accounts_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

func TestAudit(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Audit(ctx, ana, accounts.AuditQuery{})
	is(t, "member", err, accounts.ErrNotAdmin)
	for range accounts.AuditPage + 5 {
		_, _, _ = e.svc.Login(ctx, "x@b.c", "wrong password", "")
		e.clock.Advance(accounts.LockWindow)
	}
	page, err := e.svc.Audit(ctx, admin, accounts.AuditQuery{})
	if err != nil || len(page) != accounts.AuditPage || page[0].Kind != accounts.AuditSignInFailed {
		t.Fatalf("page = %d, %v", len(page), err)
	}
	rest, _ := e.svc.Audit(ctx, admin, accounts.AuditQuery{Before: page[len(page)-1].ID})
	if len(rest) != 8 || rest[7].Kind != accounts.AuditSetup { // 5 failures, Ana's invite made and accepted, setup
		t.Errorf("rest = %+v", rest)
	}
	e.repos.Fail["ListAudit"] = true
	_, err = e.svc.Audit(ctx, admin, accounts.AuditQuery{})
	is(t, "storage down", err, accountstest.ErrStorage)
}

// The query becomes the filter the store applies; anything it can't be is refused, and a member hears only that the
// log is for admins.
func TestAuditFilter(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Audit(ctx, ana, accounts.AuditQuery{Kinds: "nope", From: "yesterday"})
	is(t, "member, bad filter", err, accounts.ErrNotAdmin)

	type (
		Q = accounts.AuditQuery
		F = accounts.AuditFilter
	)
	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		q    Q
		want F
		err  error
	}{
		{"none", Q{}, F{}, nil},
		{"kinds, deduplicated", Q{Kinds: "sign_in,banned,sign_in"},
			F{Kinds: []accounts.AuditKind{accounts.AuditBanned, accounts.AuditSignIn}}, nil},
		{"unknown kind", Q{Kinds: "banned,nope"}, F{}, accounts.ErrInvalidFilter},
		{"empty kind", Q{Kinds: "banned,"}, F{}, accounts.ErrInvalidFilter},
		{"email, trimmed", Q{Email: " Ana@B.c "}, F{Email: "Ana@B.c"}, nil},
		{"email too long", Q{Email: strings.Repeat("a", accounts.MaxEmailBytes+1)}, F{}, accounts.ErrInvalidFilter},
		{"actor", Q{Actor: "admin@b.c"}, F{Actor: "admin@b.c"}, nil},
		{"actor too long", Q{Actor: strings.Repeat("a", accounts.MaxEmailBytes+1)}, F{}, accounts.ErrInvalidFilter},
		{"IPv4", Q{IP: "192.0.2.1"}, F{Net: "192.0.2.1"}, nil},
		{"IPv6, its /64", Q{IP: "2001:db8::1"}, F{Net: "2001:db8::/64"}, nil},
		{"IPv4 in IPv6", Q{IP: "::ffff:192.0.2.1"}, F{Net: "192.0.2.1"}, nil},
		{"not an IP", Q{IP: "192.0.2"}, F{}, accounts.ErrInvalidFilter},
		{"dates, in UTC", Q{From: "2026-11-01T01:00:00+01:00", To: "2026-11-01T23:00:00Z"}, F{From: from, To: to}, nil},
		{"the same instant", Q{From: "2026-11-01T00:00:00Z", To: "2026-11-01T00:00:00Z"}, F{From: from, To: from}, nil},
		{"a day, not a time", Q{From: "2026-11-01"}, F{}, accounts.ErrInvalidFilter},
		{"bad to", Q{To: "soon"}, F{}, accounts.ErrInvalidFilter},
		{"from after to", Q{From: "2026-11-02T00:00:00Z", To: "2026-11-01T00:00:00Z"}, F{}, accounts.ErrInvalidFilter},
		{"search, trimmed", Q{Q: " 50%_off "}, F{Q: "50%_off"}, nil},
		// Characters, as the app's field counts them, not bytes.
		{"search at its length", Q{Q: strings.Repeat("é", accounts.MaxAuditSearch)}, F{Q: strings.Repeat("é", accounts.MaxAuditSearch)}, nil},
		{"search too long", Q{Q: strings.Repeat("é", accounts.MaxAuditSearch+1)}, F{}, accounts.ErrInvalidFilter},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.svc.Audit(ctx, admin, c.q)
			if c.err != nil {
				is(t, "err", err, c.err)
				return
			}
			if got := e.repos.Filter(); err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("filter = %+v, %v, want %+v", got, err, c.want)
			}
		})
	}
}

// The log is pruned at the first event and then once a day, however many come; a failure waits for the next day.
func TestAuditRetention(t *testing.T) {
	kinds := func(e *env) (n int) {
		for _, ev := range e.repos.Events() {
			if ev.Kind == accounts.AuditSignInFailed {
				n++
			}
		}
		return n
	}
	fail := func(e *env) { _, _, _ = e.svc.Login(ctx, "x@b.c", "wrong password", "") }
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	fail(e)
	e.clock.Advance(accounts.DefaultAuditRetention - time.Hour)
	fail(e)
	if n := kinds(e); n != 2 {
		t.Errorf("within a year: %d events", n)
	}
	e.clock.Advance(2 * time.Hour)
	fail(e) // over a year since the first, but the log was pruned two hours ago
	if n := kinds(e); n != 3 {
		t.Errorf("pruned again within the day: %d events", n)
	}
	e.clock.Advance(23 * time.Hour)
	e.repos.Fail["PruneAudit"] = true
	fail(e)
	if n := kinds(e); n != 4 {
		t.Errorf("a failed prune: %d events", n)
	}
	e.repos.Fail["PruneAudit"] = false
	e.clock.Advance(24 * time.Hour)
	fail(e)
	if n := kinds(e); n != 4 { // the first one went
		t.Errorf("the day after: %d events", n)
	}
	list, err := e.svc.Users(ctx, admin)
	if err != nil || list[0].LastSignInAt == nil {
		t.Errorf("last sign-in: %+v, %v", list, err)
	}

	e = newEnv(t, false, accounts.Options[user]{AuditRetention: accounts.KeepAudit})
	fail(e)
	e.clock.Advance(10 * accounts.DefaultAuditRetention)
	fail(e)
	if n := kinds(e); n != 2 {
		t.Errorf("kept for ever: %d events", n)
	}

	defer func() {
		if recover() == nil {
			t.Error("a retention of 365 nanoseconds was taken")
		}
	}()
	newEnv(t, false, accounts.Options[user]{AuditRetention: 365})
}
