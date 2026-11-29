package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// zoe is an account a provider made: no password, signed in through Home with token.
func (e *extEnv) zoe(t *testing.T) (zoe domain.User, sess domain.Session, token string) {
	t.Helper()
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", Email: "zoe@home.test", EmailVerified: true, AuthTime: e.clock.now()}
	done, err := e.finish(t, e.start(t, e.make.ID, "/"))
	return done.User, e.signedIn(t, done, err), done.Session
}

// confirm has the session sign in again at p, as the one linked to the account.
func (e *extEnv) confirm(t *testing.T, me domain.User, sess domain.Session, p domain.ExternalProvider, subject string) error {
	t.Helper()
	st, err := e.svc.StartConfirm(ctx, me, sess, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: subject, AuthTime: e.clock.now()}
	_, err = e.finish(t, st)
	return err
}

// An account with no password changes how it signs in once it signed in again at one of its providers, lately, in
// this session: never with its session alone, and never counted as a wrong password.
func TestConfirmGuards(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(e *extEnv, me domain.User, sess domain.Session) error
	}{
		{"link", func(e *extEnv, me domain.User, sess domain.Session) error {
			_, err := e.svc.StartLink(ctx, me, sess, e.link.ID, "")
			return err
		}},
		{"unlink", func(e *extEnv, me domain.User, sess domain.Session) error {
			ids, _ := e.repos.ListIdentities(ctx, me.ID)
			err := e.svc.Unlink(ctx, me, sess, ids[0].ID, "")
			if errors.Is(err, ErrLastSignIn) {
				return nil // past the check
			}
			return err
		}},
		{"authenticator app", func(e *extEnv, me domain.User, sess domain.Session) error {
			_, err := e.svc.BeginTOTP(ctx, me, sess, "")
			return err
		}},
		{"passkey", func(e *extEnv, me domain.User, sess domain.Session) error {
			_, err := e.svc.PasskeyOptions(ctx, me, sess, "")
			return err
		}},
		{"set a password", func(e *extEnv, me domain.User, sess domain.Session) error {
			return e.svc.ChangePassword(ctx, me, sess, "", "a brand new password")
		}},
		{"delete the account", func(e *extEnv, me domain.User, sess domain.Session) error {
			return e.svc.DeleteMe(ctx, me, sess, "")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newExtEnv(t)
			zoe, sess, token := e.zoe(t)
			n := len(e.repos.audit)
			is(t, "session alone", tc.do(e, zoe, sess), ErrConfirmRequired)
			if len(e.repos.audit) != n {
				t.Errorf("audited %v", e.repos.kinds()[n:])
			}

			// Someone else's identity at the provider confirms nothing.
			is(t, "another's identity", e.confirm(t, zoe, sess, e.link, "ana-sub"), ErrExternalNotYours)
			is(t, "an unknown identity", e.confirm(t, zoe, sess, e.make, "nobody"), ErrExternalNotYours)
			_, sess = e.session(t, token)
			is(t, "still unconfirmed", tc.do(e, zoe, sess), ErrConfirmRequired)

			if err := e.confirm(t, zoe, sess, e.make, "zoe-sub"); err != nil {
				t.Fatal(err)
			}
			if ev := e.lastEvent(); ev.Kind != domain.AuditStepUp || ev.Detail != "ext Home" {
				t.Errorf("audit %+v", ev)
			}
			_, sess = e.session(t, token)
			e.clock.advance(ConfirmWindow)
			is(t, "confirmed too long ago", tc.do(e, zoe, sess), ErrConfirmRequired)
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
	if err != nil || !e.fed.flows[len(e.fed.flows)-1].Fresh {
		t.Fatalf("start %v, flow %+v", err, e.fed.flows)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", AuthTime: e.clock.now().Add(-time.Hour)}
	_, err = e.finish(t, st)
	is(t, "an old sign-in", err, ErrExternalNotFresh)

	st, _ = e.svc.StartConfirm(ctx, zoe, sess, e.make.ID)
	if err := e.svc.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	e.fed.claims = domain.ExternalClaims{Subject: "zoe-sub", AuthTime: e.clock.now()}
	_, err = e.finish(t, st)
	is(t, "signed out meanwhile", err, ErrExternalExpired)
	_, err = e.svc.StartConfirm(ctx, zoe, sess, "nope")
	is(t, "unknown provider", err, domain.ErrNotFound)
}

// A reset link to an account without a password says it signs in with a provider too: the password it chooses adds a
// way in, and whoever didn't ask knows which.
func TestResetNamesProviders(t *testing.T) {
	e := newExtEnv(t)
	e.svc.mailer = e.mailer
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
	if len(e.mailer.sent) != 3 || !strings.Contains(e.mailer.sent[0].body, note) || !strings.Contains(e.mailer.sent[1].body, note) ||
		strings.Contains(e.mailer.sent[2].body, "no password yet") {
		t.Errorf("sent %+v", e.mailer.sent)
	}
	// The identities unreadable: the link goes anyway, without them.
	e.repos.fail["ListIdentities"] = true
	if _, _, err := e.svc.PasswordLink(ctx, e.admin, zoe.ID); err != nil || strings.Contains(e.mailer.sent[3].body, note) {
		t.Errorf("without identities: %v, %+v", err, e.mailer.sent[3])
	}
}
