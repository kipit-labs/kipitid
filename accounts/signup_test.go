package accounts_test

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

// With email, a sign-up is an email first: the account is made, verified, when its link is opened, once. An address
// with an account gets an email saying so, and the answer is the same.
func TestSignUp(t *testing.T) {
	off := newEnv(t, false, accounts.Options[user]{Registration: true})
	off.admin(t)
	is(t, "no mail server", off.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw, ""), accounts.ErrEmailDisabled)

	e := newEnv(t, true, accounts.Options[user]{Registration: true})
	is(t, "before setup", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw, ""), accounts.ErrRegistrationClosed)
	e.admin(t)
	_, _, err := e.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "Register with a mail server", err, accounts.ErrVerifyFirst)
	is(t, "bad email", e.svc.SignUp(ctx, "nope", "Zoé", fresh(), pw, ""), accounts.ErrInvalidEmail)
	is(t, "short password", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), "short", ""), accounts.ErrPasswordShort)

	is(t, "no username", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", "", pw, ""), accounts.ErrInvalidUsername)

	username := "zoe"
	signUp := func(email string) {
		t.Helper()
		if err := e.svc.SignUp(ctx, email, " Zoé ", username, pw, ""); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
	}
	last := func() accountstest.Mail { return e.mailer.Sent[len(e.mailer.Sent)-1] }
	signUp("Zoe@b.c")
	signUp("zoe@b.c") // a second sign-up replaces the first: only the last link works
	if len(e.mailer.Sent) != 2 || e.mailer.Sent[1].To != "zoe@b.c" || e.mailer.Sent[1].Subject != "Confirm your email for kipitid" {
		t.Fatalf("sent %+v", e.mailer.Sent)
	}
	first, link := linkIn(e.mailer.Sent[0].Body), linkIn(e.mailer.Sent[1].Body)
	if !strings.HasPrefix(link, "https://id.example/verify-email#token=") {
		t.Fatalf("link %q", link)
	}
	if _, err := e.repos.GetUserByEmail(ctx, "zoe@b.c"); err == nil {
		t.Fatal("an account before its link")
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, first))
	is(t, "the replaced link", err, accounts.ErrInvalidSignUp)
	u, session, err := e.svc.VerifySignUp(ctx, tokenOf(t, link))
	if err != nil || u.Email != "zoe@b.c" || u.Name != "Zoé" || u.Username != "zoe" || u.EmailVerifiedAt == nil || u.IsAdmin() || session == "" {
		t.Fatalf("verified = %+v, %v", u, err)
	}
	if evs := e.repos.Events(); evs[len(evs)-1].Kind != accounts.AuditRegistered || evs[len(evs)-1].Detail != "email verified" {
		t.Errorf("audit %+v", evs[len(evs)-1])
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, link))
	is(t, "twice", err, accounts.ErrInvalidSignUp)

	signUp("zoe@b.c")
	if m := last(); m.Subject != "You already have a kipitid account" || !strings.Contains(m.Body, "/forgot-password") {
		t.Errorf("an address with an account got %+v", m)
	}
	if _, signups := e.repos.Links(); signups != 0 {
		t.Errorf("a sign-up kept for an address with an account: %d", signups)
	}
	banned := e.get(t, u.ID)
	at := e.clock.Now()
	banned.BannedAt = &at
	e.repos.Put(banned)
	n := len(e.mailer.Sent)
	if signUp("zoe@b.c"); len(e.mailer.Sent) != n {
		t.Errorf("a banned account got %+v", e.mailer.Sent[n:])
	}

	// A username taken since the sign-up: the link works once, so the account comes without one.
	username = "dan"
	signUp("dan@b.c")
	dan := linkIn(last().Body)
	if _, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "other@b.c", Username: "dan"}}); err != nil {
		t.Fatal(err)
	}
	if u, _, err := e.svc.VerifySignUp(ctx, tokenOf(t, dan)); err != nil || u.Username != "" {
		t.Errorf("username taken since: %+v, %v", u, err)
	}
	username = fresh()

	// An expired link, a link whose address got an account since, and registration closed since.
	signUp("bo@b.c")
	e.clock.Advance(accounts.SignUpTTL)
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, linkIn(last().Body)))
	is(t, "expired", err, accounts.ErrInvalidSignUp)
	signUp("cy@b.c")
	cy := linkIn(last().Body)
	if _, err := e.repos.CreateUser(ctx, user{Account: accounts.Account{Email: "cy@b.c"}}); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, cy))
	is(t, "taken since", err, accounts.ErrEmailTaken)
	e.svc.SetOptions(func(o *accounts.Options[user]) { o.Registration = false })
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, link))
	is(t, "closed since", err, accounts.ErrRegistrationClosed)
}

// A storage failure sends no link; a mail server down is only logged: the answer is the same.
func TestSignUpFailing(t *testing.T) {
	e := newEnv(t, true, accounts.Options[user]{Registration: true})
	e.admin(t)
	for _, method := range []string{"ReplaceSignUp", "GetUserByEmail"} {
		e.repos.Fail[method] = true
		if err := e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw, ""); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		e.repos.Fail[method] = false
	}
	e.mailer.Failing = true
	if err := e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw, ""); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if len(e.mailer.Sent) != 0 {
		t.Errorf("sent %+v", e.mailer.Sent)
	}
	e.repos.Fail["ConsumeSignUp"] = true
	_, _, err := e.svc.VerifySignUp(ctx, "x")
	is(t, "ConsumeSignUp", err, accountstest.ErrStorage)
}

// The sign-up email is in the page's language, or the first of the browser's there are emails in, else in English; an
// account that picked a language is told in that one that it exists.
func TestSignUpEmailLanguage(t *testing.T) {
	en, fr := "Confirm your email for kipitid", "Confirmez votre e-mail pour kipitid"
	e := newEnv(t, true, accounts.Options[user]{Registration: true})
	e.admin(t)
	sent := func(email, language string) string {
		t.Helper()
		if err := e.svc.SignUp(ctx, email, "Zoé", fresh(), pw, language); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		return e.mailer.Sent[len(e.mailer.Sent)-1].Subject
	}
	for language, want := range map[string]string{"fr": fr, "FR-ca": fr, "fr-FR,fr;q=0.9,en;q=0.8": fr, "de-DE, fr;q=0.5": fr, "en,fr": en,
		"": en, "de": en, "*": en, ",;-": en, "%s": en} {
		if got := sent("zoe@b.c", language); got != want {
			t.Errorf("in %q: %q, want %q", language, got, want)
		}
	}

	_, token, err := e.svc.VerifySignUp(ctx, tokenOf(t, linkIn(e.mailer.Sent[len(e.mailer.Sent)-1].Body)))
	if err != nil {
		t.Fatal(err)
	}
	en, fr = "You already have a kipitid account", "Vous avez déjà un compte kipitid"
	if got := sent("zoe@b.c", "fr"); got != fr {
		t.Errorf("an account with no language, asked in French: %q", got)
	}
	u, _, err := e.svc.Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	u.Language = "en"
	e.repos.Put(u)
	if got := sent("zoe@b.c", "fr"); got != en {
		t.Errorf("an account in English, asked in French: %q", got)
	}
}
