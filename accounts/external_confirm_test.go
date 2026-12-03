package accounts_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// An account with no password changes how it signs in once it signed in again at one of its providers, lately, in
// this session: never with its session alone, and never counted as a wrong password.
func TestConfirmGuards(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(e *extEnv, me user, sess accounts.Session) error
	}{
		{"link", func(e *extEnv, me user, sess accounts.Session) error {
			_, err := e.svc.StartLink(ctx, me, sess, e.link.ID, "")
			return err
		}},
		{"unlink", func(e *extEnv, me user, sess accounts.Session) error {
			ids, _ := e.repos.ListIdentities(ctx, me.ID)
			err := e.svc.Unlink(ctx, me, sess, ids[0].ID, "")
			if errors.Is(err, accounts.ErrLastSignIn) {
				return nil // past the check
			}
			return err
		}},
		{"authenticator app", func(e *extEnv, me user, sess accounts.Session) error {
			_, err := e.svc.BeginTOTP(ctx, me, sess, "")
			return err
		}},
		{"passkey", func(e *extEnv, me user, sess accounts.Session) error {
			_, err := e.svc.PasskeyOptions(ctx, me, sess, "")
			return err
		}},
		{"set a password", func(e *extEnv, me user, sess accounts.Session) error {
			return e.svc.ChangePassword(ctx, me, sess, "", "a brand new password")
		}},
		{"delete the account", func(e *extEnv, me user, sess accounts.Session) error {
			return e.svc.DeleteMe(ctx, me, sess, "")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			zoe, sess, token := e.zoe(t)
			n := len(e.repos.Events())
			is(t, "session alone", tc.do(e, zoe, sess), accounts.ErrConfirmRequired)
			if len(e.repos.Events()) != n {
				t.Errorf("audited %v", e.repos.Kinds()[n:])
			}

			// Someone else's identity at the provider confirms nothing.
			is(t, "another's identity", e.confirm(t, zoe, sess, e.link, "ana-sub"), accounts.ErrExternalNotYours)
			is(t, "an unknown identity", e.confirm(t, zoe, sess, e.make, "nobody"), accounts.ErrExternalNotYours)
			_, sess = e.session(t, token)
			is(t, "still unconfirmed", tc.do(e, zoe, sess), accounts.ErrConfirmRequired)

			if err := e.confirm(t, zoe, sess, e.make, "zoe-sub"); err != nil {
				t.Fatal(err)
			}
			if ev := e.lastEvent(); ev.Kind != accounts.AuditStepUp || ev.Detail != "ext Home" {
				t.Errorf("audit %+v", ev)
			}
			_, sess = e.session(t, token)
			e.clock.Advance(accounts.ConfirmWindow)
			is(t, "confirmed too long ago", tc.do(e, zoe, sess), accounts.ErrConfirmRequired)
			if err := e.confirm(t, zoe, sess, e.make, "zoe-sub"); err != nil {
				t.Fatal(err)
			}
			_, sess = e.session(t, token)
			if err := tc.do(e, zoe, sess); err != nil {
				t.Fatalf("confirmed: %v", err)
			}
		})
	}
}

// A confirmation is a fresh sign-in, in the session that asked for it, still signed in.
func TestConfirmFlow(t *testing.T) {
	e := newExtEnv(t)
	zoe, sess, token := e.zoe(t)
	st, err := e.svc.StartConfirm(ctx, zoe, sess, e.make.ID)
	if err != nil || !e.fed.Last().Fresh {
		t.Fatalf("start %v, flow %+v", err, e.fed.Flows)
	}
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", AuthTime: e.clock.Now().Add(-time.Hour)}
	_, err = e.finish(t, st)
	is(t, "an old sign-in", err, accounts.ErrExternalNotFresh)

	st, _ = e.svc.StartConfirm(ctx, zoe, sess, e.make.ID)
	if err := e.svc.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	e.fed.Identity = accounts.Identity{Subject: "zoe-sub", AuthTime: e.clock.Now()}
	_, err = e.finish(t, st)
	is(t, "signed out meanwhile", err, accounts.ErrExternalExpired)
	_, err = e.svc.StartConfirm(ctx, zoe, sess, "nope")
	is(t, "unknown provider", err, accounts.ErrNotFound)
}

// A reset link to an account without a password says it signs in with a provider too: the password it chooses adds a
// way in, and whoever didn't ask knows which.
func TestResetNamesProviders(t *testing.T) {
	e := newExtEnvMail(t, true)
	zoe, _, _ := e.zoe(t)
	const note = "This account has no password yet and signs in with Home"
	if err := e.svc.RequestPasswordReset(ctx, zoe.Email); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if _, _, err := e.svc.PasswordLink(ctx, e.admin, zoe.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.RequestPasswordReset(ctx, e.ana.Email); err != nil { // a password already: nothing to add
		t.Fatal(err)
	}
	e.svc.Wait()
	if len(e.mailer.Sent) != 3 || !strings.Contains(e.mailer.Sent[0].Body, note) || !strings.Contains(e.mailer.Sent[1].Body, note) ||
		strings.Contains(e.mailer.Sent[2].Body, "no password yet") {
		t.Errorf("sent %+v", e.mailer.Sent)
	}
	// The identities unreadable: the link goes anyway, without them.
	e.repos.Fail["ListIdentities"] = true
	if _, _, err := e.svc.PasswordLink(ctx, e.admin, zoe.ID); err != nil || strings.Contains(e.mailer.Sent[3].Body, note) {
		t.Errorf("without identities: %v, %+v", err, e.mailer.Sent[3])
	}
}
