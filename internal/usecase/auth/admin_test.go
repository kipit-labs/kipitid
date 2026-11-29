package auth

import (
	"errors"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
	"github.com/kipit-labs/kipitid/social"
)

func TestProfile(t *testing.T) {
	e := newEnv(t, false, Options{})
	me := e.admin(t)
	name, fr, lb, public := " Al ", "fr", domain.UnitLb, social.VisibilityPublic
	me, err := e.svc.UpdateMe(ctx, me, Profile{Name: &name, Language: &fr, Unit: &lb, Visibility: &public})
	if err != nil || me.Name != "Al" || me.Language != "fr" || me.Unit != lb || me.Visibility != public {
		t.Fatalf("profile = %+v, %v", me, err)
	}
	if got := e.repos.users[me.ID]; got.Name != "Al" || got.Visibility != public {
		t.Errorf("stored %+v", got)
	}
	long, de, st, everyone := strings.Repeat("a", 81), "de", domain.Unit("st"), social.Visibility("everyone")
	for _, c := range []struct {
		p    Profile
		want error
	}{
		{Profile{Name: &long}, ErrNameTooLong},
		{Profile{Language: &de}, ErrInvalidLanguage},
		{Profile{Unit: &st}, ErrInvalidUnit},
		{Profile{Visibility: &everyone}, ErrInvalidVisibility},
	} {
		_, err := e.svc.UpdateMe(ctx, me, c.p)
		is(t, "invalid profile", err, c.want)
	}
}

func TestDeleteMe(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "wrong password", e.svc.DeleteMe(ctx, ana, "nope"), ErrWrongPassword)
	if err := e.svc.DeleteMe(ctx, ana, pw); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "signed out", err, ErrSignedOut)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "only admin", e.svc.DeleteMe(ctx, admin, pw), ErrLastAdmin)
	if err := e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteMe(ctx, admin, pw); err != nil {
		t.Fatalf("with another admin: %v", err)
	}
	if e.repos.audit[len(e.repos.audit)-1].Kind != domain.AuditAccountDeleted {
		t.Error("deletion not audited")
	}
	// The last admin stays, even alone: with no account left, setup would open again to whoever comes first.
	bo = e.repos.users[bo.ID]
	is(t, "the last account", e.svc.DeleteMe(ctx, bo, pw), ErrLastAdmin)
	if st, _ := e.svc.AuthState(ctx, ""); st.SetupRequired {
		t.Error("setup open again")
	}
	e.repos.fail["DeleteUser"] = true
	is(t, "storage", e.svc.DeleteMe(ctx, bo, pw), errStorage)
}

// Two admins acting at once, each on a view from before the other's change, still leave one admin: the store
// refuses the second change.
func TestLastAdminRace(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true)
	boThen := e.repos.users[bo.ID] // Bo's request, authenticated while he was admin
	if err := e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, false); err != nil {
		t.Fatal(err)
	}
	is(t, "demote the last admin", e.svc.SetGroup(ctx, boThen, admin.ID, domain.GroupAdmin, false), ErrLastAdmin)
	if !e.repos.users[admin.ID].IsAdmin() {
		t.Error("no admin left")
	}
}

func TestBan(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "member bans", e.svc.Ban(ctx, ana, admin.ID, "x"), ErrNotAdmin)
	is(t, "no reason", e.svc.Ban(ctx, admin, ana.ID, " "), ErrReasonRequired)
	is(t, "long reason", e.svc.Ban(ctx, admin, ana.ID, strings.Repeat("a", maxBanReason+1)), ErrReasonTooLong)
	is(t, "self", e.svc.Ban(ctx, admin, admin.ID, "x"), ErrSelf)
	is(t, "unknown", e.svc.Ban(ctx, admin, "nope", "x"), domain.ErrNotFound)
	if err := e.svc.Ban(ctx, admin, ana.ID, " spam "); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "signed out", err, ErrSignedOut)
	_, _, err = e.svc.Login(ctx, "ana@b.c", pw, "")
	var ce *domain.Error
	if !errors.As(err, &ce) || ce.Code != "banned" || ce.Params["reason"] != "spam" {
		t.Fatalf("banned sign-in: %v", err)
	}
	_, _, err = e.svc.Login(ctx, "ana@b.c", "wrong password", "")
	is(t, "the reason needs the password", err, ErrWrongCredentials)
	is(t, "make a banned user admin", e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, true), ErrBannedUser)
	if err := e.svc.Unban(ctx, ana, ana.ID); !errors.Is(err, ErrNotAdmin) {
		t.Errorf("member unbans: %v", err)
	}
	if err := e.svc.Unban(ctx, admin, ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Login(ctx, "ana@b.c", pw, ""); err != nil {
		t.Errorf("after unban: %v", err)
	}
	is(t, "unban unknown", e.svc.Unban(ctx, admin, "nope"), domain.ErrNotFound)

	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true)
	is(t, "ban an admin", e.svc.Ban(ctx, admin, bo.ID, "x"), ErrAdminUser)
	ev := e.repos.audit
	if !hasEvent(ev, domain.AuditBanned, "ana@b.c", "spam") || !hasEvent(ev, domain.AuditUnbanned, "ana@b.c", "") {
		t.Errorf("audit = %+v", ev)
	}
}

func hasEvent(evs []domain.AuditEvent, kind domain.AuditKind, email, detail string) bool {
	for _, e := range evs {
		if e.Kind == kind && e.Email == email && e.Detail == detail && e.Actor == "admin@example.com" {
			return true
		}
	}
	return false
}

func TestGroupsAndUsers(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Users(ctx, ana)
	is(t, "member lists", err, ErrNotAdmin)
	is(t, "member grants", e.svc.SetGroup(ctx, ana, ana.ID, domain.GroupAdmin, true), ErrNotAdmin)
	is(t, "unknown group", e.svc.SetGroup(ctx, admin, ana.ID, "kipitrek:admin", true), ErrUnknownGroup)
	is(t, "own groups", e.svc.SetGroup(ctx, admin, admin.ID, domain.GroupAdmin, false), ErrSelf)
	if err := e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	us, err := e.svc.Users(ctx, admin)
	if err != nil || len(us) != 2 || us[0].Name != "Admin" || !us[1].IsAdmin() {
		t.Fatalf("users = %+v, %v", us, err)
	}
	if err := e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, false); err != nil {
		t.Fatal(err)
	}
	if e.repos.users[ana.ID].IsAdmin() {
		t.Error("still admin")
	}
	if !hasEvent(e.repos.audit, domain.AuditGroupAdded, "ana@b.c", "admin") || !hasEvent(e.repos.audit, domain.AuditGroupRemoved, "ana@b.c", "admin") {
		t.Errorf("audit = %+v", e.repos.audit)
	}
}

func TestAudit(t *testing.T) {
	e := newEnv(t, false, Options{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Audit(ctx, ana, "")
	is(t, "member", err, ErrNotAdmin)
	for range AuditPage + 5 {
		_, _, _ = e.svc.Login(ctx, "x@b.c", "wrong password", "")
		e.clock.advance(lockWindow)
	}
	page, err := e.svc.Audit(ctx, admin, "")
	if err != nil || len(page) != AuditPage || page[0].Kind != domain.AuditSignInFailed {
		t.Fatalf("page = %d, %v", len(page), err)
	}
	rest, _ := e.svc.Audit(ctx, admin, page[len(page)-1].ID)
	if len(rest) != 6 || rest[5].Kind != domain.AuditSetup {
		t.Errorf("rest = %+v", rest)
	}
}
