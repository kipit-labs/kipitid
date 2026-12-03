package accounts_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
)

// The invite names the app and, by language, its pitch; none, it says nothing more.
func TestInvitePitch(t *testing.T) {
	for _, c := range []struct {
		name, lang string
		pitch      map[string]string
		want       string
	}{
		{"none", "en", nil, "You have been invited to kipitid.\n"},
		{"english", "en", map[string]string{"en": ", one account for every app"}, "You have been invited to kipitid, one account for every app.\n"},
		{"french", "fr", map[string]string{"en": ", one", "fr": ", un seul compte"}, "Vous avez été invité sur kipitid, un seul compte.\n"},
		{"english for the others", "fr", map[string]string{"en": ", one"}, "Vous avez été invité sur kipitid, one.\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, true, accounts.Options[user]{Pitch: c.pitch})
			admin := e.admin(t)
			admin.Language = c.lang
			if _, err := e.svc.CreateInvite(ctx, admin, "ana@b.c", true); err != nil {
				t.Fatal(err)
			}
			if body := e.mailer.Sent[0].Body; !strings.HasPrefix(body, c.want) || strings.Contains(body, "{") {
				t.Errorf("body %q", body)
			}
		})
	}
}

// The errors that name the app or its settings say what the app passed, else stay generic; either is the declared
// error.
func TestAppWording(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{KeyName: "APP_KEY", RecoveryCommand: "app recover"})
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = nil })
	admin := e.admin(t)
	ana, token := e.member(t, admin, "ana@b.c", "Ana")
	u, sess, _ := e.svc.Authenticate(ctx, token)
	_, err := e.svc.BeginTOTP(ctx, u, sess, pw)
	says(t, err, accounts.ErrTOTPNeedsKey, "authenticator apps need APP_KEY on the server")
	_, err = e.svc.SignInOptions()
	says(t, err, accounts.ErrPasskeysOff, "passkeys need kipitid at a domain name")
	says(t, e.svc.RecoveryLink(ctx, admin, ana.ID), accounts.ErrRecoveryNeedsEmail,
		"this server sends no email: run app recover <email> on the server")

	g := newEnv(t, false, accounts.Options[user]{})
	g.svc.SetOptions(func(o *accounts.Options[user]) { o.RecoveryCommand, o.Secrets = "", nil })
	gAdmin := g.admin(t)
	bo, token := g.member(t, gAdmin, "bo@b.c", "Bo")
	u, sess, _ = g.svc.Authenticate(ctx, token)
	_, err = g.svc.BeginTOTP(ctx, u, sess, pw)
	says(t, err, accounts.ErrTOTPNeedsKey, "authenticator apps need a secret key on the server")
	_, err = g.svc.SignInOptions()
	says(t, err, accounts.ErrPasskeysOff, "passkeys need kipitid at a domain name")
	says(t, g.svc.RecoveryLink(ctx, gAdmin, bo.ID), accounts.ErrRecoveryNeedsEmail,
		"this server sends no email: ask its hoster for a recovery link")
}

func says(t *testing.T, err, want error, msg string) {
	t.Helper()
	is(t, msg, err, want)
	var e *accounts.Error
	if !errors.As(err, &e) || e.Msg != msg {
		t.Errorf("message = %v, want %q", err, msg)
	}
}

// The app's text is never a format: "100% Fit" reads as written, and the link stays whole, in every email.
func TestEmailsWithPercent(t *testing.T) {
	const link = "https://id.example/reset#token=abc%2Fdef"
	for _, m := range accounts.RenderEmails("100% Fit", ", 100% yours", link) {
		subject, body := m[0], m[1]
		if strings.Contains(subject+body, "%!") || strings.Contains(subject+body, "{") || !strings.Contains(body, link) ||
			!strings.Contains(subject+body, "100% Fit") {
			t.Errorf("email %q:\n%s", subject, body)
		}
	}
	e := newEnv(t, true, accounts.Options[user]{Brand: func(context.Context) string { return "100% Fit" }})
	admin := e.admin(t)
	if err := e.svc.RequestPasswordReset(ctx, admin.Email); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if m := e.mailer.Sent[0]; !strings.Contains(m.Body, "your 100% Fit account") || tokenOf(t, linkIn(m.Body)) == "" {
		t.Errorf("reset email %+v", m)
	}
}

// A secret that can't be opened names the app's key in the log.
func TestKeyNameInLog(t *testing.T) {
	var logs strings.Builder
	e := newEnv(t, false, accounts.Options[user]{KeyName: "APP_KEY", Log: slog.New(slog.NewTextHandler(&logs, nil))})
	admin := e.admin(t)
	_, token := e.member(t, admin, "ana@b.c", "Ana")
	secret, _, _ := e.enroll(t, token)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Secrets = nil })
	step := e.secondStep(t, "ana@b.c")
	_, _, err := e.svc.FinishSignIn(ctx, step.Token, accounts.Proof{Code: accounts.TOTPCode(secret, e.clock.Now())})
	is(t, "no key", err, accounts.ErrWrongCode)
	if !strings.Contains(logs.String(), "is APP_KEY the one") || !strings.Contains(logs.String(), "no APP_KEY") {
		t.Errorf("logs %q", logs.String())
	}
}
