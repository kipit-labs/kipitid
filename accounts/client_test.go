package accounts_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// Without the request's client, the per-network lock can't tell networks apart: sign-ins and second steps fail
// closed, and count no failure against the account.
func TestNoClient(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	step := e.secondStep(t, "ana@b.c")
	n := len(e.repos.Events())
	for name, c := range map[string]context.Context{
		"none":  context.Background(),
		"no IP": accounts.WithClient(context.Background(), accounts.Client{UserAgent: "Firefox"}),
	} {
		_, _, err := e.svc.Login(c, admin.Email, "wrong", "")
		is(t, name+": login", err, accounts.ErrNoClient)
		_, _, err = e.svc.FinishSignIn(c, step.Token, accounts.Proof{Code: "000000"})
		is(t, name+": second step", err, accounts.ErrNoClient)
	}
	if len(e.repos.Events()) != n {
		t.Errorf("recorded %v", e.repos.Events()[n:])
	}
	e.clock.Advance(30 * time.Second) // enrolling used this step's code
	if _, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())}); err != nil {
		t.Errorf("with the client: %v", err)
	}
}

// An app's own way in starts sessions only for accounts without a second factor, and never marks one passed.
func TestNewSession(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	_, err := e.svc.NewSession(ctx, ana.ID, []string{"ext", "mfa"}, e.clock.Now())
	is(t, "claims mfa", err, accounts.ErrMFAClaimed)
	tok, err := e.svc.NewSession(ctx, ana.ID, []string{"ext"}, e.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, sess, err := e.svc.Authenticate(ctx, tok); err != nil || sess.MFAAt != nil || len(sess.AMR) != 1 {
		t.Errorf("session %+v, %v", sess, err)
	}
	e.enroll(t, token)
	_, err = e.svc.NewSession(ctx, ana.ID, []string{"ext"}, e.clock.Now())
	is(t, "has a second factor", err, accounts.ErrSecondStepRequired)
	var step *accounts.SecondStep
	if err := e.svc.StartSecondStep(ctx, e.get(t, ana.ID), "ext"); !errors.As(err, &step) || step.Token == "" {
		t.Errorf("second step: %v", err)
	}
	_, err = e.svc.NewSession(ctx, "nobody", []string{"ext"}, e.clock.Now())
	is(t, "no account", err, accounts.ErrNotFound)
}

// Every way in, and every check of a token, fails closed without the client too, before it uses the token or makes
// an account: the app's limiters would count every network as one.
func TestNoClientEveryWayIn(t *testing.T) {
	home := accounts.Provider{Name: "kipitid", Issuer: homeIssuer}
	e := newEnv(t, false, accounts.Options[user]{Passkeys: &accountstest.WebAuthn{}, Home: &home, Federation: &accountstest.Federation{}})
	e.repos.AddProvider(home)
	admin := e.admin(t)
	c := context.Background()
	answer := accounts.PasskeyAnswer{Ceremony: "c"}
	for name, call := range map[string]func() error{
		"setup": func() error { _, _, err := e.svc.Setup(c, "setup", "a@b.c", "A", "aaa", pw); return err },
		"setup by passkey": func() error {
			_, _, _, err := e.svc.SetupWithPasskey(c, "setup", "a@b.c", "A", "aaa", answer)
			return err
		},
		"register":          func() error { _, _, err := e.svc.Register(c, "a@b.c", "A", "aaa", pw); return err },
		"register passkey":  func() error { _, _, _, err := e.svc.RegisterWithPasskey(c, "a@b.c", "A", "aaa", answer); return err },
		"verify sign-up":    func() error { _, _, err := e.svc.VerifySignUp(c, "t"); return err },
		"verify by passkey": func() error { _, _, _, err := e.svc.VerifySignUpWithPasskey(c, "t", answer); return err },
		"preview invite":    func() error { _, err := e.svc.PreviewInvite(c, "t"); return err },
		"accept invite":     func() error { _, _, err := e.svc.AcceptInvite(c, "t", "A", "aaa", pw); return err },
		"accept by passkey": func() error { _, _, _, err := e.svc.AcceptInviteWithPasskey(c, "t", "A", "aaa", answer); return err },
		"reset":             func() error { _, _, err := e.svc.ResetPassword(c, "t", pw, ""); return err },
		"recover options":   func() error { _, err := e.svc.RecoverOptions(c, "t"); return err },
		"recover":           func() error { _, _, _, err := e.svc.RecoverWithPasskey(c, "t", "c", "", "x", "K", nil); return err },
		"passkey sign-in":   func() error { _, _, err := e.svc.PasskeySignIn(c, "x", nil); return err },
		"provider callback": func() error { _, err := e.svc.FinishExternal(c, "s", nil); return err },
		"home":              func() error { _, _, err := e.svc.SignInHome(c, ana); return err },
		"home by passkey":   func() error { _, _, err := e.svc.LinkHomeWithPasskey(c, ana, "x", nil); return err },
		"own way in":        func() error { _, err := e.svc.NewSession(c, admin.ID, []string{"ext"}, e.clock.Now()); return err },
	} {
		is(t, name, call(), accounts.ErrNoClient)
	}
	if _, err := e.repos.GetIdentity(ctx, homeIssuer, ana.Subject); err == nil {
		t.Error("the home sign-in made an account")
	}
}
