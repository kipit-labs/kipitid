package auth

import (
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// With email, a sign-up is an email first: the account is made, verified, when its link is opened, once. An address
// with an account gets an email saying so, and the answer is the same.
func TestSignUp(t *testing.T) {
	off := newEnv(t, false, Options{Registration: true})
	off.admin(t)
	is(t, "no mail server", off.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw), ErrEmailDisabled)

	e := newEnv(t, true, Options{Registration: true})
	is(t, "before setup", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw), ErrRegistrationClosed)
	e.admin(t)
	_, _, err := e.svc.Register(ctx, "zoe@b.c", "Zoé", fresh(), pw)
	is(t, "Register with a mail server", err, errVerifyFirst)
	is(t, "bad email", e.svc.SignUp(ctx, "nope", "Zoé", fresh(), pw), ErrInvalidEmail)
	is(t, "short password", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), "short"), errPasswordShort)

	is(t, "no username", e.svc.SignUp(ctx, "zoe@b.c", "Zoé", "", pw), ErrInvalidUsername)

	username := "zoe"
	signUp := func(email string) {
		t.Helper()
		if err := e.svc.SignUp(ctx, email, " Zoé ", username, pw); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
	}
	signUp("Zoe@b.c")
	signUp("zoe@b.c") // a second sign-up replaces the first: only the last link works
	if len(e.mailer.sent) != 2 || e.mailer.sent[1].to != "zoe@b.c" || e.mailer.sent[1].subject != "Confirm your email for kipitid" {
		t.Fatalf("sent %+v", e.mailer.sent)
	}
	first, link := linkIn(e.mailer.sent[0].body), linkIn(e.mailer.sent[1].body)
	if !strings.HasPrefix(link, "https://id.example/verify-email#token=") {
		t.Fatalf("link %q", link)
	}
	if _, err := e.repos.GetUserByEmail(ctx, "zoe@b.c"); err == nil {
		t.Fatal("an account before its link")
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, first))
	is(t, "the replaced link", err, ErrInvalidSignUp)
	u, session, err := e.svc.VerifySignUp(ctx, tokenOf(t, link))
	if err != nil || u.Email != "zoe@b.c" || u.Name != "Zoé" || u.Username != "zoe" || u.EmailVerifiedAt == nil || u.IsAdmin() || session == "" {
		t.Fatalf("verified = %+v, %v", u, err)
	}
	if ev := e.repos.audit[len(e.repos.audit)-1]; ev.Kind != domain.AuditRegistered || ev.Detail != "email verified" {
		t.Errorf("audit %+v", ev)
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, link))
	is(t, "twice", err, ErrInvalidSignUp)

	signUp("zoe@b.c")
	if m := e.mailer.sent[len(e.mailer.sent)-1]; m.subject != "You already have a kipitid account" || !strings.Contains(m.body, "/forgot-password") {
		t.Errorf("an address with an account got %+v", m)
	}
	if len(e.repos.signups) != 0 {
		t.Errorf("a sign-up kept for an address with an account: %+v", e.repos.signups)
	}
	banned := e.repos.users[u.ID]
	at := e.clock.t
	banned.BannedAt = &at
	e.repos.users[u.ID] = banned
	n := len(e.mailer.sent)
	if signUp("zoe@b.c"); len(e.mailer.sent) != n {
		t.Errorf("a banned account got %+v", e.mailer.sent[n:])
	}

	// A username taken since the sign-up: the link works once, so the account comes without one.
	username = "dan"
	signUp("dan@b.c")
	dan := linkIn(e.mailer.sent[len(e.mailer.sent)-1].body)
	if _, err := e.repos.CreateUser(ctx, domain.User{Email: "other@b.c", Username: "dan"}); err != nil {
		t.Fatal(err)
	}
	if u, _, err := e.svc.VerifySignUp(ctx, tokenOf(t, dan)); err != nil || u.Username != "" {
		t.Errorf("username taken since: %+v, %v", u, err)
	}
	username = fresh()

	// An expired link, a link whose address got an account since, and registration closed since.
	signUp("bo@b.c")
	e.clock.advance(SignUpTTL)
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, linkIn(e.mailer.sent[len(e.mailer.sent)-1].body)))
	is(t, "expired", err, ErrInvalidSignUp)
	signUp("cy@b.c")
	cy := linkIn(e.mailer.sent[len(e.mailer.sent)-1].body)
	if _, err := e.repos.CreateUser(ctx, domain.User{Email: "cy@b.c"}); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, cy))
	is(t, "taken since", err, ErrEmailTaken)
	e.svc.opts.Registration = false
	_, _, err = e.svc.VerifySignUp(ctx, tokenOf(t, link))
	is(t, "closed since", err, ErrRegistrationClosed)
}

// A storage failure sends no link; a mail server down is only logged: the answer is the same.
func TestSignUpFailing(t *testing.T) {
	e := newEnv(t, true, Options{Registration: true})
	e.admin(t)
	for _, method := range []string{"ReplaceSignUp", "GetUserByEmail"} {
		e.repos.fail[method] = true
		if err := e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw); err != nil {
			t.Fatal(err)
		}
		e.svc.Wait()
		e.repos.fail[method] = false
	}
	e.mailer.failing = true
	if err := e.svc.SignUp(ctx, "zoe@b.c", "Zoé", fresh(), pw); err != nil {
		t.Fatal(err)
	}
	e.svc.Wait()
	if len(e.mailer.sent) != 0 {
		t.Errorf("sent %+v", e.mailer.sent)
	}
	e.repos.fail["ConsumeSignUp"] = true
	_, _, err := e.svc.VerifySignUp(ctx, "x")
	is(t, "ConsumeSignUp", err, errStorage)
}
