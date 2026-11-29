package auth

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

func TestAudit(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Audit(ctx, ana, AuditQuery{})
	is(t, "member", err, ErrNotAdmin)
	for range AuditPage + 5 {
		_, _, _ = e.svc.Login(ctx, "x@b.c", "wrong password", "")
		e.clock.advance(lockWindow)
	}
	page, err := e.svc.Audit(ctx, admin, AuditQuery{})
	if err != nil || len(page) != AuditPage || page[0].Kind != domain.AuditSignInFailed {
		t.Fatalf("page = %d, %v", len(page), err)
	}
	rest, _ := e.svc.Audit(ctx, admin, AuditQuery{Before: page[len(page)-1].ID})
	if len(rest) != 8 || rest[7].Kind != domain.AuditSetup { // 5 failures, Ana's invite made and accepted, setup
		t.Errorf("rest = %+v", rest)
	}
	e.repos.fail["ListAudit"] = true
	_, err = e.svc.Audit(ctx, admin, AuditQuery{})
	is(t, "storage down", err, errStorage)
}

// The query becomes the filter the store applies; anything it can't be is refused, and a member hears only that the
// log is for admins.
func TestAuditFilter(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Audit(ctx, ana, AuditQuery{Kinds: "nope", From: "yesterday"})
	is(t, "member, bad filter", err, ErrNotAdmin)

	from, to := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 23, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		q    AuditQuery
		want domain.AuditFilter
		err  error
	}{
		{"none", AuditQuery{}, domain.AuditFilter{}, nil},
		{"kinds, deduplicated", AuditQuery{Kinds: "sign_in,banned,sign_in"},
			domain.AuditFilter{Kinds: []domain.AuditKind{domain.AuditBanned, domain.AuditSignIn}}, nil},
		{"unknown kind", AuditQuery{Kinds: "banned,nope"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"empty kind", AuditQuery{Kinds: "banned,"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"email, trimmed", AuditQuery{Email: " Ana@B.c "}, domain.AuditFilter{Email: "Ana@B.c"}, nil},
		{"email too long", AuditQuery{Email: strings.Repeat("a", maxEmailBytes+1)}, domain.AuditFilter{}, ErrInvalidFilter},
		{"actor", AuditQuery{Actor: "admin@b.c"}, domain.AuditFilter{Actor: "admin@b.c"}, nil},
		{"actor too long", AuditQuery{Actor: strings.Repeat("a", maxEmailBytes+1)}, domain.AuditFilter{}, ErrInvalidFilter},
		{"IPv4", AuditQuery{IP: "192.0.2.1"}, domain.AuditFilter{Net: "192.0.2.1"}, nil},
		{"IPv6, its /64", AuditQuery{IP: "2001:db8::1"}, domain.AuditFilter{Net: "2001:db8::/64"}, nil},
		{"IPv4 in IPv6", AuditQuery{IP: "::ffff:192.0.2.1"}, domain.AuditFilter{Net: "192.0.2.1"}, nil},
		{"not an IP", AuditQuery{IP: "192.0.2"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"dates, in UTC", AuditQuery{From: "2026-11-01T01:00:00+01:00", To: "2026-11-01T23:00:00Z"},
			domain.AuditFilter{From: from, To: to}, nil},
		{"the same instant", AuditQuery{From: "2026-11-01T00:00:00Z", To: "2026-11-01T00:00:00Z"}, domain.AuditFilter{From: from, To: from}, nil},
		{"a day, not a time", AuditQuery{From: "2026-11-01"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"bad to", AuditQuery{To: "soon"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"from after to", AuditQuery{From: "2026-11-02T00:00:00Z", To: "2026-11-01T00:00:00Z"}, domain.AuditFilter{}, ErrInvalidFilter},
		{"search, trimmed", AuditQuery{Q: " 50%_off "}, domain.AuditFilter{Q: "50%_off"}, nil},
		// Characters, as the app's field counts them, not bytes.
		{"search at its length", AuditQuery{Q: strings.Repeat("é", maxAuditSearch)}, domain.AuditFilter{Q: strings.Repeat("é", maxAuditSearch)}, nil},
		{"search too long", AuditQuery{Q: strings.Repeat("é", maxAuditSearch+1)}, domain.AuditFilter{}, ErrInvalidFilter},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.repos.filter = domain.AuditFilter{}
			_, err := e.svc.Audit(ctx, admin, c.q)
			if c.err != nil {
				is(t, "err", err, c.err)
				return
			}
			if err != nil || !reflect.DeepEqual(e.repos.filter, c.want) {
				t.Errorf("filter = %+v, %v, want %+v", e.repos.filter, err, c.want)
			}
		})
	}
}
