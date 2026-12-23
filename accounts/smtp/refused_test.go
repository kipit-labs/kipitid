package smtp

import (
	"bufio"
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeServer accepts one SMTP session and returns the commands and message data it received. replies overrides the
// reply to a command, by its verb; a 220 to STARTTLS starts TLS with a certificate nobody trusts.
func fakeServer(t *testing.T, replies map[string]string) (port int, got <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	untrusted := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(untrusted.Close)
	out := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		reply := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
		var log strings.Builder
		reply("220 fake ESMTP")
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				out <- log.String()
				return
			}
			log.WriteString(line)
			cmd := strings.ToUpper(strings.TrimSpace(line))
			verb, _, _ := strings.Cut(cmd, " ")
			if r, ok := replies[verb]; ok {
				reply(r)
				if verb == "STARTTLS" && strings.HasPrefix(r, "220") {
					_ = tls.Server(conn, untrusted.TLS).Handshake()
					out <- log.String()
					return
				}
				continue
			}
			switch {
			case strings.HasPrefix(cmd, "EHLO"):
				reply("250 fake")
			case cmd == "DATA":
				reply("354 go ahead")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					log.WriteString(l)
				}
				reply("250 queued")
			case cmd == "QUIT":
				reply("221 bye")
				out <- log.String()
				return
			default:
				reply("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, out
}

// A server that offers no STARTTLS gets nothing in the clear, neither credentials nor mail, unless it runs on this
// machine or Insecure says so: an attacker on the path would otherwise strip STARTTLS and read reset links.
func TestSendRequiresTLS(t *testing.T) {
	for _, insecure := range []bool{false, true} {
		port, got := fakeServer(t, nil)
		m, err := New(Config{Host: "mail.example", Port: port, From: "noreply@kipitid.test", Security: Auto, Insecure: insecure})
		if err != nil {
			t.Fatal(err)
		}
		m.addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) // mail.example, served here
		err = m.Send(context.Background(), "alice@example.com", "s", "b")
		session := <-got
		if insecure {
			if err != nil || !strings.Contains(session, "MAIL FROM") {
				t.Errorf("insecure: %v\n%s", err, session)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "STARTTLS") || strings.Contains(session, "MAIL FROM") {
			t.Errorf("sent in the clear: %v\n%s", err, session)
		}
	}
}

// A server that refuses a step gets an error back, never a mail taken for sent, and nothing past the step: wrong
// credentials, a certificate that doesn't verify or a port 465 server without TLS get no mail at all.
func TestSendRefused(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cfg     Config
		replies map[string]string
		want    string
		notSent string
	}{
		{name: "the sender", replies: map[string]string{"MAIL": "550 no relay"}, want: "no relay", notSent: "RCPT"},
		{name: "the recipient", replies: map[string]string{"RCPT": "550 no such user"}, want: "no such user", notSent: "DATA"},
		{name: "the message", replies: map[string]string{"DATA": "554 rejected"}, want: "rejected", notSent: "Subject:"},
		{name: "wrong credentials", cfg: Config{Username: "kipitid", Password: "wrong"},
			replies: map[string]string{"EHLO": "250-fake\r\n250 AUTH PLAIN", "AUTH": "535 bad credentials"}, want: "sign-in refused", notSent: "MAIL FROM"},
		{name: "a sign-in it doesn't take", cfg: Config{Username: "kipitid", Password: "secret"},
			want: "clear the username", notSent: "MAIL FROM"},
		{name: "no sign-in method we know", cfg: Config{Username: "kipitid", Password: "secret"},
			replies: map[string]string{"EHLO": "250-fake\r\n250 AUTH XOAUTH2"}, want: "no supported sign-in method", notSent: "MAIL FROM"},
		{name: "a certificate that doesn't verify", replies: map[string]string{"EHLO": "250-fake\r\n250 STARTTLS", "STARTTLS": "220 ready"},
			want: "STARTTLS", notSent: "MAIL FROM"},
		{name: "port 465 without TLS", cfg: Config{Port: 465}, want: "cannot connect", notSent: "MAIL FROM"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port, got := fakeServer(t, tc.replies)
			tc.cfg.Host, tc.cfg.From, tc.cfg.Security = "127.0.0.1", "noreply@kipitid.test", Auto
			if tc.cfg.Port == 0 {
				tc.cfg.Port = port
			}
			m, err := New(tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			m.addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			err = m.Send(context.Background(), "alice@example.com", "s", "b")
			if session := <-got; err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(session, tc.notSent) {
				t.Errorf("err = %v\n%s", err, session)
			}
		})
	}
}

// Insecure lets mail go in the clear, never the password.
func TestPasswordNeverInTheClear(t *testing.T) {
	port, got := fakeServer(t, map[string]string{"EHLO": "250-fake\r\n250 AUTH LOGIN"})
	m, err := New(Config{Host: "mail.example", Port: port, From: "noreply@kipitid.test", Username: "kipitid", Password: "secret", Security: Auto, Insecure: true})
	if err != nil {
		t.Fatal(err)
	}
	m.addr = net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	err = m.Send(context.Background(), "alice@example.com", "s", "b")
	if session := <-got; err == nil || !strings.Contains(err.Error(), "password in clear text") || strings.Contains(session, "AUTH") {
		t.Errorf("err = %v\n%s", err, session)
	}
}

// A server that accepts and then says nothing doesn't hold the app past the context's end.
func TestSendStops(t *testing.T) {
	l, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	m, err := New(Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, From: "noreply@kipitid.test", Security: Auto})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := m.Send(ctx, "alice@example.com", "s", "b"); err == nil {
		t.Error("sent to a server that says nothing")
	}
}

func TestLocal(t *testing.T) {
	for host, want := range map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true, "mailpit": false, "smtp.example.com": false} {
		if local(host) != want {
			t.Errorf("local(%q) = %v", host, !want)
		}
	}
}
