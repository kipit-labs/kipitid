package client_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kipit-labs/kipitid/client"
	"github.com/kipit-labs/kipitid/client/clienttest"
)

// Start sends the admin to kipitid's approval page with the app's request; kipitid sends the browser back with a
// code, which Exchange trades, with the verifier, for the app's client, once.
func TestConnect(t *testing.T) {
	k := clienttest.NewKipitid(t, "kipitchat", "s3cret")
	ctx := context.Background()
	verifier := "a-verifier-of-at-least-forty-three-characters-long"
	sum := sha256.Sum256([]byte(verifier))
	r := client.ConnectRequest{AppURL: "https://chat.example.com", Name: "kipitchat", Kind: "kipitchat", State: "st",
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:])}
	var c client.Connector
	to, err := c.Start(ctx, k.URL+"/", r)
	u, _ := url.Parse(to)
	if err != nil || u.Scheme+"://"+u.Host+u.Path != k.URL+"/connect" || u.Query().Get("app_url") != r.AppURL || u.Query().Get("name") != r.Name ||
		u.Query().Get("kind") != r.Kind || u.Query().Get("state") != "st" || u.Query().Get("code_challenge") != r.Challenge {
		t.Fatalf("start = %s, %v", to, err)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if res, err := noFollow.Get(k.URL + "/connect?state=st"); err != nil || res.StatusCode != http.StatusBadRequest {
		t.Fatalf("a request without the app's URL: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	res, err := noFollow.Get(to)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	back, _ := url.Parse(res.Header.Get("Location"))
	if back.Host != "chat.example.com" || back.Path != client.ConnectedPath || back.Query().Get("state") != "st" || back.Query().Get("iss") != k.URL {
		t.Fatalf("back to %s", back)
	}
	code := back.Query().Get("code")
	if _, _, err := c.Exchange(ctx, k.URL, code, "another-verifier-of-at-least-forty-three-characters"); err == nil {
		t.Error("a wrong verifier: no error")
	}
	res, _ = noFollow.Get(to)
	res.Body.Close()
	code = mustCode(t, res)
	id, secret, err := c.Exchange(ctx, k.URL, code, verifier)
	if err != nil || id != "kipitchat" || secret != "s3cret" {
		t.Fatalf("exchange = %q %q %v", id, secret, err)
	}
	_, _, err = c.Exchange(ctx, k.URL, code, verifier)
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "connect_code_invalid" || apiErr.Status != http.StatusBadRequest {
		t.Errorf("a code used: %v", err)
	}
}

func mustCode(t *testing.T, res *http.Response) string {
	t.Helper()
	back, _ := url.Parse(res.Header.Get("Location"))
	if back.Query().Get("code") == "" {
		t.Fatalf("no code: %s", back)
	}
	return back.Query().Get("code")
}

// An OpenID Connect provider that isn't kipitid, a discovery naming another site's page or another issuer, or none,
// is ErrNotKipitid; kipitid failing or down isn't.
func TestConnectNotKipitid(t *testing.T) {
	ctx := context.Background()
	var c client.Connector
	if _, err := c.Start(ctx, clienttest.New(t, "app", "s").URL, client.ConnectRequest{}); !errors.Is(err, client.ErrNotKipitid) {
		t.Errorf("a plain provider: %v", err)
	}
	var discovery string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(discovery))
	}))
	t.Cleanup(srv.Close)
	for name, c := range map[string]struct {
		status       int
		doc          string
		notKipitid   bool
		exchangeFail bool
	}{
		"another site's page": {200, `{"issuer":"` + srv.URL + `","kipitid_connect_endpoint":"https://evil.example.com/connect"}`, true, false},
		"another issuer":      {200, `{"issuer":"https://evil.example.com","kipitid_connect_endpoint":"` + srv.URL + `/connect"}`, true, false},
		"no discovery":        {404, ``, true, false},
		"not JSON":            {200, `<html>`, true, false},
		"failing":             {502, ``, false, false},
	} {
		status, discovery = c.status, c.doc
		_, err := client.Connector{}.Start(ctx, srv.URL, client.ConnectRequest{})
		if err == nil || errors.Is(err, client.ErrNotKipitid) != c.notKipitid {
			t.Errorf("%s: %v", name, err)
		}
	}
	srv.Close()
	if _, err := c.Start(ctx, srv.URL, client.ConnectRequest{}); err == nil || errors.Is(err, client.ErrNotKipitid) {
		t.Errorf("down: %v", err)
	}
	if _, _, err := c.Exchange(ctx, srv.URL, "code", "v"); err == nil {
		t.Error("exchange, down: no error")
	}
	if _, err := c.Start(ctx, "http://bad host", client.ConnectRequest{}); err == nil {
		t.Error("a bad issuer: no error")
	}
	if _, _, err := c.Exchange(ctx, "http://bad host", "code", "v"); err == nil {
		t.Error("exchange at a bad issuer: no error")
	}
}

// An answer with no client is an error.
func TestConnectExchangeNoClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"clientId":"x"}`)) }))
	t.Cleanup(srv.Close)
	if _, _, err := (client.Connector{HTTPClient: srv.Client()}).Exchange(context.Background(), srv.URL, "c", "v"); err == nil {
		t.Error("no secret: no error")
	}
}

// An answer that isn't JSON is an error too.
func TestConnectExchangeNotJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`<html>`)) }))
	t.Cleanup(srv.Close)
	if _, _, err := (client.Connector{}).Exchange(context.Background(), srv.URL, "c", "v"); err == nil {
		t.Error("not JSON: no error")
	}
}
