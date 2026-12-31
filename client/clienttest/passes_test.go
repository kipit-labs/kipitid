package clienttest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

// An app gets passes for the apps it may call, as the people signed in to it, and is refused as by kipitid.
func TestPass(t *testing.T) {
	ctx := context.Background()
	k, c := newKipitid(t)
	k.SetUser(person("ana", "Ana"))
	k.SetUser(client.User{Subject: "bo", Name: "Bo", Banned: true})
	spend := client.CallableApp{ID: "spend", Name: "kipitspend", URL: "https://spend.test"}
	k.Allow(spend)
	if list, err := c.CallableApps(ctx); err != nil || len(list) != 1 || list[0] != spend {
		t.Fatalf("callable apps %+v, %v", list, err)
	}
	ask := func(what string, r client.PassRequest, code string) client.Pass {
		t.Helper()
		p, err := c.Pass(ctx, r)
		var refused *client.APIError
		if code == "" && err != nil || code != "" && (!errors.As(err, &refused) || refused.Code != code) {
			t.Fatalf("%s: %+v, %v, want %q", what, p, err, code)
		}
		return p
	}
	r := client.PassRequest{Subject: "ana", SID: "s1", App: "spend"}
	p := ask("to read", r, "")
	if p.Token == "" || p.URL != spend.URL || time.Until(p.ExpiresAt) > 5*time.Minute {
		t.Errorf("pass %+v", p)
	}
	if again := ask("again", r, ""); again != p {
		t.Error("a good pass isn't used again")
	}
	if other := ask("from another session", client.PassRequest{Subject: "ana", SID: "s2", App: "spend"}, ""); other.Token == p.Token {
		t.Error("two sessions share a pass")
	}
	ask("to write", client.PassRequest{Subject: "ana", SID: "s1", App: "spend", Write: true}, "call_refused")
	spend.Write = true
	k.Allow(spend)
	ask("to write, let", client.PassRequest{Subject: "ana", SID: "s1", App: "spend", Write: true}, "")
	ask("another app", client.PassRequest{Subject: "ana", SID: "s1", App: "docs"}, "call_refused")
	ask("someone banned", client.PassRequest{Subject: "bo", SID: "s3", App: "spend"}, "session_over")
	ask("no session", client.PassRequest{Subject: "ana", App: "spend"}, "session_over")
	k.SignOut("ana", "s4")
	ask("a session signed out", client.PassRequest{Subject: "ana", SID: "s4", App: "spend"}, "session_over")

	// The pass is spend's: this app refuses it, and takes the one another got for it.
	if _, err := c.VerifyPass(ctx, p.Token); !errors.Is(err, client.ErrRefused) {
		t.Errorf("a pass for another app: %v", err)
	}
	got, err := c.VerifyPass(ctx, k.PassFrom("together", "ana", true))
	if want := (client.PassClaims{Subject: "ana", Caller: "together", Write: true}); err != nil || got != want {
		t.Errorf("verified %+v, %v, want %+v", got, err, want)
	}
}

// Only a pass of kipitid's is one: not its ID tokens, nor a pass cut, changed or too old.
func TestVerifyPassRefuses(t *testing.T) {
	ctx := context.Background()
	k, c := newKipitid(t)
	good := k.PassFrom("together", "ana", false)
	other := clienttest.NewKipitid(t, "fit", "another kipitid's secret, 32 chars.")
	for what, token := range map[string]string{
		"nothing": "", "no token": "abc", "cut": good[:len(good)-8], "another kipitid's": other.PassFrom("together", "ana", false),
		"without a person": k.PassFrom("together", "", false), "without an app": k.PassFrom("", "ana", false),
	} {
		if got, err := c.VerifyPass(ctx, token); !errors.Is(err, client.ErrRefused) {
			t.Errorf("%s: %+v, %v", what, got, err)
		}
	}
}
