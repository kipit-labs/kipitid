package sqlite

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func TestAuditFilter(t *testing.T) {
	s := newStore(t)
	t0 := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	for _, e := range []domain.AuditEvent{
		{Detail: "0", Kind: domain.AuditSignInFailed, Email: "Ana@B.c", At: at(0), IP: "192.0.2.1", Net: "192.0.2.1", UserAgent: "Firefox"},
		{Detail: "1 pwd otp mfa", Kind: domain.AuditSignIn, Email: "ana@b.c", At: at(10), IP: "2001:db8::1", Net: "2001:db8::/64", UserAgent: "Safari"},
		{Detail: "2 50% off", Kind: domain.AuditBanned, Email: "bo@b.c", Actor: "Admin@b.c", At: at(20), IP: "2001:db8::2", Net: "2001:db8::/64"},
		{Detail: "3 50 percent", Kind: domain.AuditUnbanned, Email: "bo@b.c", Actor: "admin@b.c", At: at(30), IP: "2001:db8:1::1", Net: "2001:db8:1::/64"},
		{Detail: "4 a_b", Kind: domain.AuditGroupAdded, Email: "cy@b.c", Actor: "admin@b.c", At: at(40)},
		{Detail: `5 a\b`, Kind: domain.AuditSignIn, Email: "x_y@b.c", At: at(50)},
	} {
		if err := s.Record(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name string
		f    domain.AuditFilter
		want string // the events' first detail characters, newest first
	}{
		{"none", domain.AuditFilter{}, "543210"},
		{"kinds", domain.AuditFilter{Kinds: []domain.AuditKind{domain.AuditSignIn, domain.AuditBanned}}, "521"},
		{"email, whatever its case", domain.AuditFilter{Email: "ANA@b.c"}, "10"},
		{"email, not a pattern", domain.AuditFilter{Email: "x%"}, ""},
		{"actor", domain.AuditFilter{Actor: "admin@B.C"}, "432"},
		{"IPv4", domain.AuditFilter{Net: "192.0.2.1"}, "0"},
		{"IPv6 /64", domain.AuditFilter{Net: "2001:db8::/64"}, "21"},
		{"from", domain.AuditFilter{From: at(30)}, "543"},
		{"to", domain.AuditFilter{To: at(10)}, "10"},
		{"from and to", domain.AuditFilter{From: at(10), To: at(30)}, "321"},
		{"search in detail", domain.AuditFilter{Q: "50"}, "32"},
		{"% is a character", domain.AuditFilter{Q: "50%"}, "2"},
		{"_ is a character", domain.AuditFilter{Q: "a_b"}, "4"},
		{`\ is a character`, domain.AuditFilter{Q: `a\b`}, "5"},
		{"search in email, whatever its case", domain.AuditFilter{Q: "ANA@"}, "10"},
		{"search in actor", domain.AuditFilter{Q: "admin@"}, "432"},
		{"search in IP", domain.AuditFilter{Q: "db8:1"}, "3"},
		{"search in user agent", domain.AuditFilter{Q: "safari"}, "1"},
		{"all at once", domain.AuditFilter{Kinds: []domain.AuditKind{domain.AuditSignIn}, Email: "ana@b.c", Net: "2001:db8::/64",
			From: at(0), To: at(10), Q: "otp"}, "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			evs, err := s.ListAudit(ctx, c.f, "", 10)
			if err != nil || details(evs) != c.want {
				t.Errorf("got %q, %v, want %q", details(evs), err, c.want)
			}
		})
	}
	// Pages of a filtered log go on where the last one stopped.
	f := domain.AuditFilter{Q: "b.c"}
	page, _ := s.ListAudit(ctx, f, "", 4)
	rest, err := s.ListAudit(ctx, f, page[3].ID, 4)
	if details(page) != "5432" || details(rest) != "10" || err != nil {
		t.Errorf("pages %q %q, %v", details(page), details(rest), err)
	}
}

func details(evs []domain.AuditEvent) string {
	var b strings.Builder
	for _, e := range evs {
		b.WriteByte(e.Detail[0])
	}
	return b.String()
}

// The filters on kind, source, email and actor read an index instead of the whole log.
func TestAuditFilterIndexes(t *testing.T) {
	s := newStore(t)
	type step struct {
		ID, Parent, Notused int
		Detail              string
	}
	for _, c := range []struct{ where, index string }{
		{"kind IN ('banned', 'sign_in')", "audit_events_kind"},
		{"net = '192.0.2.1'", "audit_events_net"},
		{"email = 'Ana@b.c' COLLATE NOCASE", "audit_events_email_nocase"},
		{"actor = 'Admin@b.c' COLLATE NOCASE", "audit_events_actor_nocase"},
	} {
		var plan []step
		if err := s.db.NewRaw("EXPLAIN QUERY PLAN SELECT * FROM audit_events WHERE "+c.where+" ORDER BY id DESC LIMIT 100").Scan(ctx, &plan); err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(plan, func(p step) bool {
			return strings.Contains(p.Detail, "USING INDEX "+c.index)
		}) {
			t.Errorf("%s: plan %+v", c.where, plan)
		}
	}
}

// The users list's last sign-in reads each email's sign-ins from an index, not the whole log.
func TestLastSignInIndex(t *testing.T) {
	s := newStore(t)
	var plan []struct {
		ID, Parent, Notused int
		Detail              string
	}
	q := "EXPLAIN QUERY PLAN SELECT (SELECT max(at) FROM audit_events WHERE email = u.email AND kind IN (?)) FROM users AS u"
	if err := s.db.NewRaw(q, bun.List(domain.SignInKinds)).Scan(ctx, &plan); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fmt.Sprint(plan), "INDEX audit_events_email_kind_at") {
		t.Errorf("plan %+v", plan)
	}
}
