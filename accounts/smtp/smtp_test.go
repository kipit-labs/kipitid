package smtp

import (
	"context"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts/smtp/smtptest"
)

// A message reaches the server with its sender, recipient, subject and text intact, accents included.
func TestSend(t *testing.T) {
	srv := smtptest.NewServer(t)
	m, err := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: None, From: "kipitid <fit@example.com>"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.Send(ctx, "ana@example.com", "Réinitialiser\nvotre mot de passe", "Bonjour Ana,\nhttps://fit.example/reset?token=abc\n"); err != nil {
		t.Fatal(err)
	}
	got := <-srv.Messages
	if !strings.HasPrefix(got.From, "MAIL FROM:<fit@example.com>") || len(got.To) != 1 || got.To[0] != "RCPT TO:<ana@example.com>" {
		t.Errorf("envelope = %+v", got)
	}
	msg, err := mail.ReadMessage(strings.NewReader(got.Data))
	if err != nil {
		t.Fatal(err)
	}
	subject, _ := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	body, _ := io.ReadAll(quotedprintable.NewReader(msg.Body))
	if subject != "Réinitialiser votre mot de passe" || !strings.Contains(string(body), "Bonjour Ana,\r\nhttps://fit.example/reset?token=abc") {
		t.Errorf("subject %q, body %q", subject, body)
	}
}

func TestConfigRefused(t *testing.T) {
	for name, c := range map[string]Config{
		"no host":             {Port: 587, Security: StartTLS, From: "a@b.c"},
		"bad port":            {Host: "smtp.example.com", Port: 0, Security: StartTLS, From: "a@b.c"},
		"unknown security":    {Host: "smtp.example.com", Port: 587, Security: "ssl", From: "a@b.c"},
		"password in clear":   {Host: "smtp.example.com", Port: 25, Security: None, Username: "u", From: "a@b.c"},
		"sender not an email": {Host: "smtp.example.com", Port: 587, Security: StartTLS, From: "kipitid"},
	} {
		if _, err := New(c); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// STARTTLS is required when asked for: a server that doesn't offer it gets nothing.
func TestStartTLSRequired(t *testing.T) {
	srv := smtptest.NewServer(t)
	m, _ := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: StartTLS, From: "fit@example.com"})
	if err := m.Send(context.Background(), "ana@example.com", "x", "x"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("err = %v", err)
	}
}

// Over STARTTLS, the mailer signs in with PLAIN, or LOGIN where that's all the server offers; a wrong password and an
// untrusted certificate stop it before anything is sent.
func TestSignIn(t *testing.T) {
	srv := smtptest.NewTLSServer(t, "secret")
	send := func(user, password string, trust bool) error {
		m, err := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: StartTLS, Username: user, Password: password, From: "fit@example.com"})
		if err != nil {
			t.Fatal(err)
		}
		if trust {
			m.roots = srv.Roots
		}
		return m.Send(context.Background(), "ana@example.com", "x", "x")
	}
	if err := send("fit", "secret", true); err != nil {
		t.Fatal(err)
	}
	if got := <-srv.Messages; got.User != "fit" {
		t.Errorf("signed in as %q", got.User)
	}
	if err := send("fit", "wrong", true); err == nil || !strings.Contains(err.Error(), "sign-in refused") {
		t.Errorf("wrong password: %v", err)
	}
	if err := send("fit", "secret", false); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("untrusted certificate: %v", err)
	}
}

// Office 365 offers LOGIN alone.
func TestSignInWithLogin(t *testing.T) {
	srv := smtptest.NewServer(t, "AUTH LOGIN")
	srv.Password = "secret"
	m, err := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: Auto, Username: "fit", Password: "secret", From: "fit@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), "ana@example.com", "x", "x"); err != nil {
		t.Fatal(err)
	}
	if got := <-srv.Messages; got.User != "fit" {
		t.Errorf("signed in as %q", got.User)
	}
}

func TestLoginAuth(t *testing.T) {
	a := loginAuth{"fit", "secret"}
	if mech, _, _ := a.Start(nil); mech != "LOGIN" {
		t.Errorf("mechanism %q", mech)
	}
	for challenge, want := range map[string]string{"Username:": "fit", "Password:": "secret"} {
		if got, err := a.Next([]byte(challenge), true); err != nil || string(got) != want {
			t.Errorf("%s → %q, %v", challenge, got, err)
		}
	}
	if _, err := a.Next([]byte("Token:"), true); err == nil {
		t.Error("an unknown challenge answered")
	}
	if got, _ := a.Next(nil, false); got != nil {
		t.Errorf("done → %q", got)
	}
}

// A bad recipient, a server that isn't there, or TLS against a plain server fail without sending.
func TestSendFails(t *testing.T) {
	srv := smtptest.NewServer(t)
	m, _ := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: None, From: "fit@example.com"})
	ctx := context.Background()
	for _, to := range []string{"not an address", "a@b.co\r\nBcc: x@y.z"} {
		if err := m.Send(ctx, to, "x", "x"); err == nil {
			t.Errorf("sent to %q", to)
		}
	}
	tlsToPlain, _ := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: TLS, From: "fit@example.com"})
	if err := tlsToPlain.Send(ctx, "ana@example.com", "x", "x"); err == nil {
		t.Error("TLS to a plain server")
	}
	gone, _ := New(Config{Host: "127.0.0.1", Port: 1, Security: None, From: "fit@example.com"})
	if err := gone.Send(ctx, "ana@example.com", "x", "x"); err == nil || !strings.Contains(err.Error(), "cannot connect") {
		t.Errorf("no server: %v", err)
	}
	signIn, _ := New(Config{Host: "127.0.0.1", Port: srv.Port, Security: StartTLS, Username: "u", From: "fit@example.com"})
	if err := signIn.Send(ctx, "ana@example.com", "x", "x"); err == nil {
		t.Error("STARTTLS to a server without it")
	}
}
