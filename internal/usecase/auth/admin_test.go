package auth

import (
	"context"
	"errors"
	"slices"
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
	is(t, "wrong password", e.svc.DeleteMe(ctx, ana, domain.Session{}, "nope"), ErrWrongPassword)
	if err := e.svc.DeleteMe(ctx, ana, domain.Session{}, pw); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "signed out", err, ErrSignedOut)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "only admin", e.svc.DeleteMe(ctx, admin, domain.Session{}, pw), ErrLastAdmin)
	if err := e.svc.SetGroup(ctx, admin, bo.ID, domain.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteMe(ctx, admin, domain.Session{}, pw); err != nil {
		t.Fatalf("with another admin: %v", err)
	}
	if e.repos.audit[len(e.repos.audit)-1].Kind != domain.AuditAccountDeleted {
		t.Error("deletion not audited")
	}
	// The last admin stays, even alone: with no account left, setup would open again to whoever comes first.
	bo = e.repos.users[bo.ID]
	is(t, "the last account", e.svc.DeleteMe(ctx, bo, domain.Session{}, pw), ErrLastAdmin)
	if st, _ := e.svc.AuthState(ctx, ""); st.SetupRequired {
		t.Error("setup open again")
	}
	e.repos.fail["DeleteUser"] = true
	is(t, "storage", e.svc.DeleteMe(ctx, bo, domain.Session{}, pw), errStorage)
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

// Every change to who is in is logged: sign-ups, invites made, revoked and accepted, devices signed out.
func TestAuditedEvents(t *testing.T) {
	e := newEnv(t, false, Options{Registration: true})
	admin := e.admin(t)
	if _, _, err := e.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw); err != nil {
		t.Fatal(err)
	}
	inv, _ := e.svc.CreateInvite(ctx, admin, "ana@b.c", false)
	other, _ := e.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	if err := e.svc.DeleteInvite(ctx, admin, other.ID); err != nil {
		t.Fatal(err)
	}
	ana, token, _ := e.svc.AcceptInvite(ctx, tokenOf(t, inv.Link), "Ana", fresh(), pw)
	_, phone, _ := e.svc.Login(ctx, "ana@b.c", pw, "")
	_, here, _ := e.svc.Authenticate(ctx, token)
	_, phoneSess, _ := e.svc.Authenticate(ctx, phone)
	if err := e.svc.RevokeSession(ctx, ana, here, phoneSess.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RevokeOtherSessions(ctx, ana, here); err != nil {
		t.Fatal(err)
	}
	for _, want := range []domain.AuditEvent{
		{Kind: domain.AuditRegistered, Email: "zoe@b.c"},
		{Kind: domain.AuditInviteCreated, Email: "ana@b.c", Actor: "admin@example.com"},
		{Kind: domain.AuditInviteDeleted, Email: "bo@b.c", Actor: "admin@example.com"},
		{Kind: domain.AuditInviteAccepted, Email: "ana@b.c"},
		{Kind: domain.AuditSessionRevoked, Email: "ana@b.c"},
		{Kind: domain.AuditOtherSessionsRevoked, Email: "ana@b.c"},
	} {
		if !slices.ContainsFunc(e.repos.audit, func(ev domain.AuditEvent) bool {
			return ev.Kind == want.Kind && ev.Email == want.Email && ev.Actor == want.Actor
		}) {
			t.Errorf("no %s for %s in %+v", want.Kind, want.Email, e.repos.audit)
		}
	}
}

// With apps declaring groups, an admin grants those too; a group an app no longer declares can still be taken away,
// but not given.
func TestAppGroups(t *testing.T) {
	e := newEnv(t, false, Options{Groups: func(context.Context) ([]string, error) { return []string{domain.GroupAdmin, "jellyfin:user"}, nil }})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	gs, err := e.svc.AdminGroups(ctx, admin)
	if err != nil || !slices.Equal(gs, []string{domain.GroupAdmin, "jellyfin:user"}) {
		t.Fatalf("groups = %v, %v", gs, err)
	}
	_, err = e.svc.AdminGroups(ctx, ana)
	is(t, "member lists the groups", err, ErrNotAdmin)
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:user", true); err != nil {
		t.Fatal(err)
	}
	is(t, "undeclared", e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:old", true), ErrUnknownGroup)
	is(t, "not an app's", e.svc.SetGroup(ctx, admin, ana.ID, "old", false), ErrUnknownGroup)
	_ = e.repos.SetGroup(ctx, ana.ID, "jellyfin:old", true) // declared once
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "jellyfin:old", false); err != nil {
		t.Fatal(err)
	}
	if got := e.repos.users[ana.ID].Groups; !slices.Equal(got, []string{"jellyfin:user"}) {
		t.Errorf("Ana's groups = %v", got)
	}
	if !hasEvent(e.repos.audit, domain.AuditGroupAdded, "ana@b.c", "jellyfin:user") {
		t.Error("no audit event")
	}
}

// The apps' groups come from storage too: when it fails, nobody is put in a group.
func TestAppGroupsFailing(t *testing.T) {
	e := newEnv(t, false, Options{Groups: func(context.Context) ([]string, error) { return nil, errStorage }})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "grant", e.svc.SetGroup(ctx, admin, ana.ID, domain.GroupAdmin, true), errStorage)
	_, err := e.svc.AdminGroups(ctx, admin)
	is(t, "list", err, errStorage)
}
