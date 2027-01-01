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

// A full pass says who its person is, as their sign-in would, and no other pass stands for it; forgotten, the next is new.
func TestFullPass(t *testing.T) {
	ctx := context.Background()
	k := clienttest.NewKipitid(t, "fit", "a secret of thirty-two characters")
	k.SetUser(client.User{Subject: "ana", Name: "Ana"})
	c := client.New(client.Config{Issuer: k.URL, ClientID: "fit", ClientSecret: "a secret of thirty-two characters", AppURL: "https://fit.test"}, nil)
	r := client.PassRequest{Subject: "ana", SID: "s", App: "fit", Full: true}
	var refused *client.APIError
	k.Allow(client.CallableApp{ID: "fit", URL: "https://fit.test", Write: true})
	if _, err := c.Pass(ctx, r); !errors.As(err, &refused) || refused.Code != "call_refused" {
		t.Errorf("let to write only: %v", err)
	}
	k.Allow(client.CallableApp{ID: "fit", URL: "https://fit.test", Write: true, Full: true})
	first, err := c.Pass(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.VerifyFullPass(ctx, first.Token)
	if err != nil || id.Subject != "ana" || id.Name != "Ana" || id.Email != "ana@kipitid.test" || id.SID != "s" || id.Admin || time.Since(id.AuthTime) > time.Minute {
		t.Errorf("full %+v, %v", id, err)
	}
	if p, err := c.VerifyPass(ctx, first.Token); err != nil || p != (client.PassClaims{Subject: "ana", Caller: "fit", Write: true}) {
		t.Errorf("a full one where any is taken: %+v, %v", p, err)
	}
	c.ForgetPass(r)
	if p, err := c.Pass(ctx, r); err != nil || p.Token == first.Token {
		t.Errorf("forgotten: the same one, %v", err)
	}
	for what, token := range map[string]string{"one to write": k.PassFrom("world", "ana", true), "no pass": "x"} {
		if got, err := c.VerifyFullPass(ctx, token); !errors.Is(err, client.ErrRefused) {
			t.Errorf("%s: %+v, %v", what, got, err)
		}
	}
	bo := &clienttest.User{Subject: "bo", Email: "bo@b.c", Name: "Bo", Username: "bo", SID: "s2"}
	if id, err := c.VerifyFullPass(ctx, k.FullPassFrom("world", bo)); err != nil || id.Subject != "bo" || id.Email != "bo@b.c" || id.Username != "bo" || id.SID != "s2" {
		t.Errorf("bo's %+v, %v", id, err)
	}
}
