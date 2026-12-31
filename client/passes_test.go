package client_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

// A pass is asked for again shortly before it ends, and refused once it ended.
func TestPassExpires(t *testing.T) {
	ctx := context.Background()
	k := clienttest.NewKipitid(t, "fit", "a secret of thirty-two characters")
	k.SetUser(client.User{Subject: "ana", Name: "Ana"})
	k.Allow(client.CallableApp{ID: "fit", URL: "https://fit.test"}) // itself, to check what it gets
	c := client.New(client.Config{Issuer: k.URL, ClientID: "fit", ClientSecret: "a secret of thirty-two characters", AppURL: "https://fit.test"}, nil)
	at := func(d time.Duration) { client.SetNow(c, func() time.Time { return time.Now().Add(d) }) }
	r := client.PassRequest{Subject: "ana", SID: "s", App: "fit"}
	first, err := c.Pass(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	at(4 * time.Minute)
	if p, err := c.Pass(ctx, r); err != nil || p != first {
		t.Errorf("while good: a new one, %v", err)
	}
	if _, err := c.VerifyPass(ctx, first.Token); err != nil {
		t.Errorf("while good: %v", err)
	}
	at(4*time.Minute + 45*time.Second)
	if p, err := c.Pass(ctx, r); err != nil || p.Token == first.Token {
		t.Errorf("about to end: the same one, %v", err)
	}
	at(6 * time.Minute)
	if _, err := c.VerifyPass(ctx, first.Token); !errors.Is(err, client.ErrRefused) {
		t.Errorf("ended: %v", err)
	}
}

// A kipitid never reached is told apart from a bad pass; another provider has no passes.
func TestPassWithoutKipitid(t *testing.T) {
	ctx := context.Background()
	down := client.New(client.Config{Issuer: "http://127.0.0.1:1", ClientID: "fit"}, nil)
	if _, err := down.VerifyPass(ctx, "x"); !errors.Is(err, client.ErrUnavailable) {
		t.Errorf("kipitid down: %v", err)
	}
	p := clienttest.New(t, "fit", "secret")
	c := client.New(client.Config{Issuer: p.URL, ClientID: "fit", ClientSecret: "secret"}, nil)
	if _, err := c.Pass(ctx, client.PassRequest{}); !errors.Is(err, client.ErrNotKipitid) {
		t.Errorf("another provider: %v", err)
	}
}
