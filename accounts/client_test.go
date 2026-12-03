package accounts_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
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
