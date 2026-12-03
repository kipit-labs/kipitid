package accounts_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// An account without a password (a passkey's, or a provider's) signs in with no password, as slowly as a wrong one;
// its reset email names the app's other ways in (SignsInWith), so a password adds one instead of surprising them.
func TestAccountWithoutPassword(t *testing.T) {
	asked := ""
	e := newEnv(t, true, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{},
		SignsInWith: func(_ context.Context, userID string) []string { asked = userID; return []string{"Home"} }})
	admin := e.admin(t)
	inv, _ := e.svc.CreateInvite(ctx, admin, "bo@b.c", false)
	p := e.newPasskey(t, "k-bo")
	bo, _, _, err := e.svc.AcceptInviteWithPasskey(ctx, tokenOf(t, inv.Link), "Bo", fresh(), p)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.Login(ctx, "bo@b.c", "", "")
	is(t, "no password", err, accounts.ErrWrongCredentials)
	for _, email := range []string{"bo@b.c", admin.Email} {
		if err := e.svc.RequestPasswordReset(ctx, email); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.Wait()
	body := map[string]string{}
	for _, m := range e.mailer.Sent {
		body[m.To] = m.Body
	}
	if !strings.Contains(body["bo@b.c"], "signs in with Home") || strings.Contains(body[admin.Email], "Home") || asked != bo.ID {
		t.Errorf("asked for %q, sent %+v", asked, e.mailer.Sent)
	}
}

// Without usernames, accounts are made without one.
func TestNoUsernames(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{Registration: true})
	e.admin(t)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Usernames = false })
	u, _, err := e.svc.Register(ctx, "bo@b.c", "Bo", "ignored", pw)
	if err != nil || u.Username != "" {
		t.Errorf("registered %+v, %v", u, err)
	}
}

// A reset link is stored before it is sent, or not sent: the failure stays in the background, unseen by whoever
// asked.
func TestResetStorageFails(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{})
	admin := e.admin(t)
	for _, m := range []string{"GetReset", "ReplaceReset"} {
		clear(e.repos.Fail)
		e.repos.Fail[m] = true
		if err := e.svc.RequestPasswordReset(ctx, admin.Email); err != nil {
			t.Errorf("%s: %v", m, err)
		}
		e.svc.Wait()
	}
	if len(e.mailer.Sent) != 0 {
		t.Errorf("sent %+v", e.mailer.Sent)
	}
}
