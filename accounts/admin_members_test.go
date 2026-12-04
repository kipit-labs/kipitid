package accounts_test

import (
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// An admin sees where a member is signed in and signs them out of one browser or all, without banning them.
func TestAdminEndsSessions(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, first := e.member(t, admin, "ana@b.c", "Ana")
	_, second, err := e.svc.Login(ctx, "ana@b.c", pw, "")
	if err != nil {
		t.Fatal(err)
	}

	_, err = e.svc.UserSessions(ctx, ana, ana.ID)
	is(t, "a member lists", err, accounts.ErrNotAdmin)
	_, err = e.svc.UserSessions(ctx, admin, admin.ID)
	is(t, "own sessions", err, accounts.ErrSelf)
	_, err = e.svc.UserSessions(ctx, admin, "nope")
	is(t, "unknown", err, accounts.ErrNotFound)
	list, err := e.svc.UserSessions(ctx, admin, ana.ID)
	if err != nil || len(list) != 2 || list[0].Current || list[1].Current {
		t.Fatalf("UserSessions = %+v, %v", list, err)
	}

	is(t, "a member ends one", e.svc.RevokeUserSession(ctx, ana, ana.ID, list[0].ID), accounts.ErrNotAdmin)
	is(t, "own through admin", e.svc.RevokeUserSession(ctx, admin, admin.ID, list[0].ID), accounts.ErrSelf)
	bo, _ := e.member(t, admin, "bo@b.c", "Bo")
	is(t, "someone else's session", e.svc.RevokeUserSession(ctx, admin, bo.ID, list[0].ID), accounts.ErrNotFound)
	if err := e.svc.RevokeUserSession(ctx, admin, ana.ID, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if after, _ := e.svc.UserSessions(ctx, admin, ana.ID); len(after) != 1 || after[0].ID != list[1].ID {
		t.Errorf("after ending one = %+v", after)
	}

	is(t, "a member ends all", e.svc.RevokeUserSessions(ctx, ana, ana.ID), accounts.ErrNotAdmin)
	is(t, "own all through admin", e.svc.RevokeUserSessions(ctx, admin, admin.ID), accounts.ErrSelf)
	if err := e.svc.RevokeUserSessions(ctx, admin, ana.ID); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{first, second} {
		_, _, err := e.svc.Authenticate(ctx, token)
		is(t, "signed out", err, accounts.ErrSignedOut)
	}
	if _, _, err := e.svc.Login(ctx, "ana@b.c", pw, ""); err != nil {
		t.Errorf("not banned: %v", err)
	}
	ev := e.repos.Events()
	if !hasEvent(ev, accounts.AuditSessionRevoked, "ana@b.c", "") || !hasEvent(ev, accounts.AuditSessionsRevoked, "ana@b.c", "") {
		t.Errorf("audit = %+v", ev)
	}

	e.repos.Fail["DeleteUserSessions"] = true
	is(t, "storage", e.svc.RevokeUserSessions(ctx, admin, ana.ID), accountstest.ErrStorage)
}
