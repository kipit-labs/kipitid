package accounts_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

func TestDeleteMe(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "wrong password", e.svc.DeleteMe(ctx, ana, accounts.Session{}, "nope"), accounts.ErrWrongPassword)
	if err := e.svc.DeleteMe(ctx, ana, accounts.Session{}, pw); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "signed out", err, accounts.ErrSignedOut)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "only admin", e.svc.DeleteMe(ctx, admin, accounts.Session{}, pw), accounts.ErrLastAdmin)
	if err := e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteMe(ctx, admin, accounts.Session{}, pw); err != nil {
		t.Fatalf("with another admin: %v", err)
	}
	if e.repos.Events()[len(e.repos.Events())-1].Kind != accounts.AuditAccountDeleted {
		t.Error("deletion not audited")
	}
	// The last admin stays, even alone: with no account left, setup would open again to whoever comes first.
	bo = e.get(t, bo.ID)
	is(t, "the last account", e.svc.DeleteMe(ctx, bo, accounts.Session{}, pw), accounts.ErrLastAdmin)
	if st, _ := e.svc.State(ctx, ""); st.SetupRequired {
		t.Error("setup open again")
	}
	e.repos.Fail["DeleteUser"] = true
	is(t, "storage", e.svc.DeleteMe(ctx, bo, accounts.Session{}, pw), accountstest.ErrStorage)
}

// Two admins acting at once, each on a view from before the other's change, still leave one admin: the store
// refuses the second change.
func TestLastAdminRace(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	boThen := e.get(t, bo.ID) // Bo's request, authenticated while he was admin
	if err := e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, false); err != nil {
		t.Fatal(err)
	}
	is(t, "demote the last admin", e.svc.SetGroup(ctx, boThen, admin.ID, accounts.GroupAdmin, false), accounts.ErrLastAdmin)
	if !e.get(t, admin.ID).IsAdmin() {
		t.Error("no admin left")
	}
}

func TestBan(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	is(t, "member bans", e.svc.Ban(ctx, ana, admin.ID, "x"), accounts.ErrNotAdmin)
	is(t, "no reason", e.svc.Ban(ctx, admin, ana.ID, " "), accounts.ErrReasonRequired)
	is(t, "long reason", e.svc.Ban(ctx, admin, ana.ID, strings.Repeat("a", accounts.MaxBanReason+1)), accounts.ErrReasonTooLong)
	is(t, "self", e.svc.Ban(ctx, admin, admin.ID, "x"), accounts.ErrSelf)
	is(t, "unknown", e.svc.Ban(ctx, admin, "nope", "x"), accounts.ErrNotFound)
	if err := e.svc.Ban(ctx, admin, ana.ID, " spam "); err != nil {
		t.Fatal(err)
	}
	_, _, err := e.svc.Authenticate(ctx, token)
	is(t, "signed out", err, accounts.ErrSignedOut)
	_, _, err = e.svc.Login(ctx, "ana@b.c", pw, "")
	var ce *accounts.Error
	if !errors.As(err, &ce) || ce.Code != "banned" || ce.Params["reason"] != "spam" {
		t.Fatalf("banned sign-in: %v", err)
	}
	_, _, err = e.svc.Login(ctx, "ana@b.c", "wrong password", "")
	is(t, "the reason needs the password", err, accounts.ErrWrongCredentials)
	is(t, "make a banned user admin", e.svc.SetGroup(ctx, admin, ana.ID, accounts.GroupAdmin, true), accounts.ErrBannedUser)
	if err := e.svc.Unban(ctx, ana, ana.ID); !errors.Is(err, accounts.ErrNotAdmin) {
		t.Errorf("member unbans: %v", err)
	}
	if err := e.svc.Unban(ctx, admin, ana.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Login(ctx, "ana@b.c", pw, ""); err != nil {
		t.Errorf("after unban: %v", err)
	}
	is(t, "unban unknown", e.svc.Unban(ctx, admin, "nope"), accounts.ErrNotFound)

	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	_ = e.svc.SetGroup(ctx, admin, bo.ID, accounts.GroupAdmin, true)
	is(t, "ban an admin", e.svc.Ban(ctx, admin, bo.ID, "x"), accounts.ErrAdminUser)
	ev := e.repos.Events()
	if !hasEvent(ev, accounts.AuditBanned, "ana@b.c", "spam") || !hasEvent(ev, accounts.AuditUnbanned, "ana@b.c", "") {
		t.Errorf("audit = %+v", ev)
	}
}

func hasEvent(evs []accounts.AuditEvent, kind accounts.AuditKind, email, detail string) bool {
	for _, e := range evs {
		if e.Kind == kind && e.Email == email && e.Detail == detail && e.Actor == "admin@example.com" {
			return true
		}
	}
	return false
}

func TestGroupsAndUsers(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.Users(ctx, ana)
	is(t, "member lists", err, accounts.ErrNotAdmin)
	is(t, "member grants", e.svc.SetGroup(ctx, ana, ana.ID, accounts.GroupAdmin, true), accounts.ErrNotAdmin)
	is(t, "own groups", e.svc.SetGroup(ctx, admin, admin.ID, accounts.GroupAdmin, false), accounts.ErrSelf)
	if err := e.svc.SetGroup(ctx, admin, ana.ID, accounts.GroupAdmin, true); err != nil {
		t.Fatal(err)
	}
	us, err := e.svc.Users(ctx, admin)
	if err != nil || len(us) != 2 || us[0].Name != "Admin" || !us[1].IsAdmin() {
		t.Fatalf("users = %+v, %v", us, err)
	}
	if err := e.svc.SetGroup(ctx, admin, ana.ID, accounts.GroupAdmin, false); err != nil {
		t.Fatal(err)
	}
	if e.get(t, ana.ID).IsAdmin() {
		t.Error("still admin")
	}
	if !hasEvent(e.repos.Events(), accounts.AuditGroupAdded, "ana@b.c", "admin") || !hasEvent(e.repos.Events(), accounts.AuditGroupRemoved, "ana@b.c", "admin") {
		t.Errorf("audit = %+v", e.repos.Events())
	}
}

// Only the groups the app lists are given (admin alone by default); any comes off, a group no longer listed too.
func TestAllowedGroups(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	if gs, err := e.svc.AdminGroups(ctx, admin); err != nil || !slices.Equal(gs, []string{accounts.GroupAdmin}) {
		t.Fatalf("groups = %v, %v", gs, err)
	}
	_, err := e.svc.AdminGroups(ctx, ana)
	is(t, "a member lists them", err, accounts.ErrNotAdmin)
	is(t, "not listed", e.svc.SetGroup(ctx, admin, ana.ID, "editors", true), accounts.ErrUnknownGroup)
	is(t, "a member asks first", e.svc.SetGroup(ctx, ana, admin.ID, "editors", true), accounts.ErrNotAdmin)
	groups := []string{accounts.GroupAdmin, "editors"}
	e.svc.SetOptions(func(o *accounts.Options[user]) {
		o.Groups = func(context.Context) ([]string, error) { return groups, nil }
	})
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "editors", true); err != nil {
		t.Fatal(err)
	}
	groups = []string{accounts.GroupAdmin}
	if err := e.svc.SetGroup(ctx, admin, ana.ID, "editors", false); err != nil || len(e.get(t, ana.ID).Groups) != 0 {
		t.Fatalf("taken away: %v, %v", err, e.get(t, ana.ID).Groups)
	}
	e.svc.SetOptions(func(o *accounts.Options[user]) {
		o.Groups = func(context.Context) ([]string, error) { return nil, accountstest.ErrStorage }
	})
	is(t, "listing fails", e.svc.SetGroup(ctx, admin, ana.ID, accounts.GroupAdmin, true), accountstest.ErrStorage)
	_, err = e.svc.AdminGroups(ctx, admin)
	is(t, "listing them fails", err, accountstest.ErrStorage)
}

// A ban whose sessions can't be ended fails, unaudited: the banned person mustn't stay signed in.
func TestBanSessionsFail(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	e.repos.Fail["DeleteUserSessions"] = true
	is(t, "ban", e.svc.Ban(ctx, admin, ana.ID, "spam"), accountstest.ErrStorage)
	if hasEvent(e.repos.Events(), accounts.AuditBanned, "ana@b.c", "spam") {
		t.Error("audited")
	}
}

// Every change to who is in is logged: sign-ups, invites made, revoked and accepted, devices signed out.
func TestAuditedEvents(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Registration: true})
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
	for _, want := range []accounts.AuditEvent{
		{Kind: accounts.AuditRegistered, Email: "zoe@b.c"},
		{Kind: accounts.AuditInviteCreated, Email: "ana@b.c", Actor: "admin@example.com"},
		{Kind: accounts.AuditInviteDeleted, Email: "bo@b.c", Actor: "admin@example.com"},
		{Kind: accounts.AuditInviteAccepted, Email: "ana@b.c"},
		{Kind: accounts.AuditSessionRevoked, Email: "ana@b.c"},
		{Kind: accounts.AuditOtherSessionsRevoked, Email: "ana@b.c"},
	} {
		if !slices.ContainsFunc(e.repos.Events(), func(ev accounts.AuditEvent) bool {
			return ev.Kind == want.Kind && ev.Email == want.Email && ev.Actor == want.Actor
		}) {
			t.Errorf("no %s for %s in %+v", want.Kind, want.Email, e.repos.Events())
		}
	}
}
