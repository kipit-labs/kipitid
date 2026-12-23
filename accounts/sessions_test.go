package accounts_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// A check by the app refuses whom a request is refused, and isn't a use: an idle session still runs out.
func TestCheckSession(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	hash := accounts.HashToken(token)
	before, _ := e.repos.GetSession(ctx, hash)

	e.clock.Advance(accounts.IdleTTL - time.Hour)
	hub := accounts.WithClient(context.Background(), accounts.Client{IP: "203.0.113.9"})
	u, sess, err := e.svc.CheckSession(hub, token)
	if err != nil || u.ID != ana.ID || sess.TokenHash != hash {
		t.Fatalf("live: %+v %+v, %v", u, sess, err)
	}
	if after, _ := e.repos.GetSession(ctx, hash); !after.LastUsedAt.Equal(before.LastUsedAt) || after.IP != before.IP {
		t.Errorf("touched: %+v, was %+v", after, before)
	}
	e.clock.Advance(2 * time.Hour)
	_, _, err = e.svc.CheckSession(hub, token)
	is(t, "idle", err, accounts.ErrSignedOut)

	login := func() string {
		_, token, err := e.svc.Login(ctx, "ana@b.c", pw, "")
		is(t, "login", err, nil)
		return token
	}
	refused := func(what, token string) {
		t.Helper()
		u, sess, err := e.svc.CheckSession(ctx, token)
		is(t, what, err, accounts.ErrSignedOut)
		if u.ID != "" || sess.ID != "" {
			t.Errorf("%s: says %+v %+v", what, u, sess)
		}
	}
	refused("no token", "")
	refused("unknown", "nope")
	token = login()
	is(t, "logout", e.svc.Logout(ctx, token), nil)
	refused("signed out", token)
	token = login()
	is(t, "ban", e.svc.Ban(ctx, admin, ana.ID, "spam"), nil)
	refused("banned", token)
	// A session that started as the ban ran.
	if err := e.repos.CreateSession(ctx, accounts.Session{ID: "race", UserID: ana.ID, TokenHash: accounts.HashToken("race"), LastUsedAt: e.clock.Now(), ExpiresAt: e.clock.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	refused("a session racing the ban", "race")
}

func TestCheckSessionKipitid(t *testing.T) {
	e := newHomeEnv(t, false, true)
	me, _, token := e.signIn(t, withAuthTime(ana, e.clock.Now()))
	if _, _, err := e.svc.CheckSession(ctx, token); err != nil {
		t.Fatal(err)
	}
	e.k.Ban(me.ID, true)
	_, _, err := e.svc.CheckSession(ctx, token)
	is(t, "banned at kipitid", err, accounts.ErrSignedOut)
}

func TestOnSessionsEnded(t *testing.T) {
	var ended []string
	var e *env
	var watching string // a token whose session must be gone when the app is told
	e = newEnv(t, false, accounts.Options[user]{OnSessionsEnded: func(ctx context.Context, id string) {
		ended = append(ended, id)
		if _, _, err := e.svc.CheckSession(ctx, watching); err == nil {
			t.Error("told before the session ended")
		}
		if ctx.Err() != nil {
			t.Error("the request's end reaches the app")
		}
	}})
	admin := e.admin(t)
	ana, _ := e.member(t, admin, "ana@b.c", "Ana")
	login := func() (string, accounts.Session) {
		_, token, err := e.svc.Login(ctx, "ana@b.c", pw, "")
		is(t, "login", err, nil)
		_, sess, _ := e.svc.Authenticate(ctx, token)
		return token, sess
	}
	told := func(what string, want ...string) {
		t.Helper()
		if !slices.Equal(ended, want) {
			t.Errorf("%s: told %v, want %v", what, ended, want)
		}
		ended = nil
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()

	watching, _ = login()
	is(t, "logout", e.svc.Logout(gone, watching), nil)
	told("logout", ana.ID)
	is(t, "logout again", e.svc.Logout(ctx, watching), nil)
	told("logout again")

	_, here := login()
	for what, end := range map[string]func(sid string) error{
		"revoked":              func(sid string) error { return e.svc.RevokeSession(ctx, ana, here, sid) },
		"others revoked":       func(string) error { return e.svc.RevokeOtherSessions(ctx, ana, here) },
		"revoked by an admin":  func(sid string) error { return e.svc.RevokeUserSession(ctx, admin, ana.ID, sid) },
		"all, by an admin":     func(string) error { return e.svc.RevokeUserSessions(ctx, admin, ana.ID) },
		"the password changed": func(string) error { return e.svc.ChangePassword(ctx, ana, here, pw, pw) },
	} {
		var sess accounts.Session
		watching, sess = login()
		is(t, what, end(sess.ID), nil)
		told(what, ana.ID)
	}
	watching, _ = login()
	is(t, "ban", e.svc.Ban(ctx, admin, ana.ID, "spam"), nil)
	told("ban", ana.ID)
	is(t, "unban", e.svc.Unban(ctx, admin, ana.ID), nil)
	watching, _ = login()
	e.repos.Fail["DeleteUserSessions"] = true
	is(t, "storage", e.svc.RevokeUserSessions(ctx, admin, ana.ID), errStorage)
	told("nothing ended")
	e.repos.Fail["DeleteUserSessions"] = false
	is(t, "delete", e.svc.DeleteUser(ctx, admin, ana.ID), nil)
	told("deleted by an admin", ana.ID)
	bo, token := e.member(t, admin, "bo@b.c", "Bo")
	watching = token
	_, sess, _ := e.svc.Authenticate(ctx, token)
	is(t, "delete me", e.svc.DeleteMe(ctx, bo, sess, pw), nil)
	told("deleted", bo.ID)
}
