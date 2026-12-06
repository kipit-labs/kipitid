package provider

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/internal/domain"
)

const verifier = "a-verifier-of-at-least-forty-three-characters-long"

func s256(v string) string {
	sum := sha256.Sum256([]byte(v))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func chatRequest() ConnectRequest {
	return ConnectRequest{AppURL: "https://chat.example.com", Name: "kipitchat", Kind: "kipitchat", State: "st",
		CodeChallenge: s256(verifier), ClientID: "kipitchat"}
}

// approve approves req and returns the code the app's callback gets, after checking where it goes.
func approve(t *testing.T, s *Service, req ConnectRequest) string {
	t.Helper()
	back, err := s.ApproveConnect(ctx, admin, req, false, "https://id.example.com")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(back)
	if err != nil || u.Scheme+"://"+u.Host+u.Path != "https://chat.example.com/api/kipitid/connected" || u.Query().Get("state") != "st" ||
		u.Query().Get("iss") != "https://id.example.com" || u.Query().Get("code") == "" {
		t.Fatalf("back to %s, %v", back, err)
	}
	return u.Query().Get("code")
}

// An admin approves an app's request; its server trades the code and its verifier for a kipit client whose every URL
// comes from the app's URL, made only then. The world turns on, the app can call /api/v1, and the audit log names the
// admin and the app's host.
func TestConnect(t *testing.T) {
	s, repos, _ := newService(t)
	s.envWorld = false // a kipitid with no kipit app yet
	req := chatRequest()

	p, err := s.PreviewConnect(ctx, admin, req)
	if err != nil || p.Host != "chat.example.com" || p.ClientID != "kipitchat" || p.Name != "kipitchat" ||
		!slices.Equal(p.RedirectURIs, []string{"https://chat.example.com/api/auth/oidc/callback"}) ||
		!slices.Equal(p.PostLogoutRedirectURIs, []string{"https://chat.example.com/"}) || p.Poke != "https://chat.example.com/api/kipitid/poke" {
		t.Fatalf("preview %+v, %v", p, err)
	}
	code := approve(t, s, req)
	if len(repos.clients) != 0 {
		t.Fatalf("a client before the exchange: %+v", repos.clients)
	}
	id, sec, err := s.ExchangeConnect(ctx, code, verifier)
	if err != nil || id != "kipitchat" || len(sec) < 32 {
		t.Fatalf("exchange = %q, %q, %v", id, sec, err)
	}
	c := repos.clients["kipitchat"]
	if c.Profile != "kipit" || c.Poke != p.Poke || !slices.Equal(c.RedirectURIs, p.RedirectURIs) || c.Name != "kipitchat" ||
		slices.Contains(c.SecretHashes, sec) || c.CreatedAt.IsZero() {
		t.Errorf("client %+v", c)
	}
	if err := s.CheckApp(ctx, "kipitchat", sec); err != nil {
		t.Errorf("its secret on /api/v1: %v", err)
	}
	if !s.World() {
		t.Error("World is off with a kipit app connected")
	}
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditClientCreated || ev.Actor != "admin@b.c" ||
		ev.Detail != "kipitchat: connected from chat.example.com" {
		t.Errorf("audit %+v", ev)
	}
	_, _, err = s.ExchangeConnect(ctx, code, verifier)
	isErr(t, "a code used", err, ErrConnectCode)

	// Taken now: the next one of its kind gets kipitchat-2.
	if p, err := s.PreviewConnect(ctx, admin, req); err != nil || p.ClientID != "kipitchat-2" {
		t.Errorf("preview of a second one = %+v, %v", p, err)
	}
	_, err = s.ApproveConnect(ctx, admin, req, false, "https://id.example.com")
	isErr(t, "approve a taken ID", err, ErrClientTaken)

	// Deleting it turns the world off again.
	if err := s.DeleteClient(ctx, admin, "kipitchat"); err != nil || s.World() {
		t.Errorf("delete = %v, World = %v", err, s.World())
	}
}

// A code works once, for ConnectTTL, with its verifier: a wrong verifier spends it and is logged. Members and bad
// requests get nothing; a denial goes back with access_denied and no code.
func TestConnectRefusals(t *testing.T) {
	s, repos, clk := newService(t)
	req := chatRequest()

	code := approve(t, s, req)
	_, _, err := s.ExchangeConnect(ctx, code, "another-verifier-of-at-least-forty-three-characters")
	isErr(t, "a wrong verifier", err, ErrConnectCode)
	if ev := repos.audit[len(repos.audit)-1]; ev.Kind != domain.AuditConnectRefused || !strings.Contains(ev.Detail, "chat.example.com") {
		t.Errorf("audit %+v", ev)
	}
	_, _, err = s.ExchangeConnect(ctx, code, verifier)
	isErr(t, "its right verifier after a wrong one", err, ErrConnectCode)

	code = approve(t, s, req)
	clk.t = clk.t.Add(ConnectTTL)
	_, _, err = s.ExchangeConnect(ctx, code, verifier)
	isErr(t, "an expired code", err, ErrConnectCode)
	_, _, err = s.ExchangeConnect(ctx, "never-given", verifier)
	isErr(t, "an unknown code", err, ErrConnectCode)

	back, err := s.ApproveConnect(ctx, admin, req, true, "https://id.example.com")
	if u, _ := url.Parse(back); err != nil || u.Query().Get("error") != "access_denied" || u.Query().Get("code") != "" || u.Query().Get("state") != "st" {
		t.Errorf("denied: back to %s, %v", back, err)
	}

	_, err = s.PreviewConnect(ctx, member, req)
	isErr(t, "a member previews", err, domain.ErrNotAdmin)
	_, err = s.ApproveConnect(ctx, member, req, false, "https://id.example.com")
	isErr(t, "a member approves", err, domain.ErrNotAdmin)

	for name, c := range map[string]struct {
		edit func(*ConnectRequest)
		want error
	}{
		"http":            {func(r *ConnectRequest) { r.AppURL = "http://chat.example.com" }, ErrAppURL},
		"a path":          {func(r *ConnectRequest) { r.AppURL = "https://chat.example.com/evil" }, ErrAppURL},
		"a query":         {func(r *ConnectRequest) { r.AppURL = "https://chat.example.com?x=1" }, ErrAppURL},
		"a user":          {func(r *ConnectRequest) { r.AppURL = "https://me@chat.example.com" }, ErrAppURL},
		"no host":         {func(r *ConnectRequest) { r.AppURL = "https://" }, ErrAppURL},
		"no state":        {func(r *ConnectRequest) { r.State = "" }, ErrConnectRequest},
		"a long state":    {func(r *ConnectRequest) { r.State = strings.Repeat("s", 513) }, ErrConnectRequest},
		"no challenge":    {func(r *ConnectRequest) { r.CodeChallenge = "" }, ErrConnectRequest},
		"a bad kind":      {func(r *ConnectRequest) { r.Kind = "Kipit Chat" }, ErrConnectRequest},
		"a long name":     {func(r *ConnectRequest) { r.Name = strings.Repeat("n", 81) }, ErrClientNameLong},
		"a bad client ID": {func(r *ConnectRequest) { r.ClientID = "a:b" }, ErrClientID},
		"an env ID":       {func(r *ConnectRequest) { r.ClientID = "trek" }, ErrClientTaken},
	} {
		r := chatRequest()
		c.edit(&r)
		_, err := s.ApproveConnect(ctx, admin, r, false, "https://id.example.com")
		isErr(t, name, err, c.want)
	}
	// localhost may be http, as redirect URIs: an app tried on a laptop.
	local := chatRequest()
	local.AppURL = "http://localhost:8080/"
	if p, err := s.PreviewConnect(ctx, admin, local); err != nil || p.Poke != "http://localhost:8080/api/kipitid/poke" {
		t.Errorf("localhost = %+v, %v", p, err)
	}
}

// Approvals waiting are capped; expired ones make room.
func TestConnectBusy(t *testing.T) {
	s, _, clk := newService(t)
	for range MaxPendingConnects {
		approve(t, s, chatRequest())
	}
	_, err := s.ApproveConnect(ctx, admin, chatRequest(), false, "https://id.example.com")
	isErr(t, "one too many", err, ErrConnectBusy)
	clk.t = clk.t.Add(ConnectTTL + time.Second)
	approve(t, s, chatRequest())
}

// A store failing while the client is made fails the exchange, and spends the code.
func TestConnectStorageFails(t *testing.T) {
	s, repos, _ := newService(t)
	code := approve(t, s, chatRequest())
	repos.fail = map[string]bool{"CreateClient": true}
	if _, _, err := s.ExchangeConnect(ctx, code, verifier); err == nil {
		t.Fatal("exchange with the store down: no error")
	}
	repos.fail = nil
	_, _, err := s.ExchangeConnect(ctx, code, verifier)
	isErr(t, "the code again", err, ErrConnectCode)
	repos.fail = map[string]bool{"GetClient": true}
	_, err = s.PreviewConnect(ctx, admin, chatRequest())
	isErr(t, "preview with the store down", err, errStorage)
	_, err = s.ApproveConnect(ctx, admin, chatRequest(), false, "https://id.example.com")
	isErr(t, "approve with the store down", err, errStorage)
}

// An app made with the same ID between the approval and the exchange wins: the exchange is refused, nothing replaced.
func TestConnectRace(t *testing.T) {
	s, repos, _ := newService(t)
	code := approve(t, s, chatRequest())
	if _, _, err := s.CreateClient(ctx, admin, "kipitchat", vault); err != nil {
		t.Fatal(err)
	}
	_, _, err := s.ExchangeConnect(ctx, code, verifier)
	isErr(t, "an ID taken meanwhile", err, ErrClientTaken)
	if c := repos.clients["kipitchat"]; c.Profile != "oidc" || c.Name != "Vault" {
		t.Errorf("the app made meanwhile became %+v", c)
	}
	// Every ID of its kind taken: the admin picks one.
	for n := 2; n <= maxFreeID; n++ {
		if _, _, err := s.CreateClient(ctx, admin, fmt.Sprintf("kipitchat-%d", n), vault); err != nil {
			t.Fatal(err)
		}
	}
	if p, err := s.PreviewConnect(ctx, admin, chatRequest()); err != nil || p.ClientID != "" {
		t.Errorf("preview with every ID taken = %+v, %v", p, err)
	}
}

// A kipit app made by connecting keeps the kipit rules in the panel: its poke URL can be changed, an oidc app gets
// none.
func TestPanelPoke(t *testing.T) {
	s, _, _ := newService(t)
	id, _, err := s.ExchangeConnect(ctx, approve(t, s, chatRequest()), verifier)
	if err != nil {
		t.Fatal(err)
	}
	set := ClientSettings{Name: "kipitchat", RedirectURIs: []string{"https://chat.example.com/api/auth/oidc/callback"}, Poke: "http://chat:8080/api/kipitid/poke"}
	if c, err := s.UpdateClient(ctx, admin, id, set); err != nil || c.Poke != set.Poke || c.Profile != "kipit" {
		t.Errorf("update = %+v, %v", c, err)
	}
	set.Poke = "ftp://chat"
	_, err = s.UpdateClient(ctx, admin, id, set)
	isErr(t, "an ftp poke", err, ErrPoke)
	_, _, err = s.CreateClient(ctx, admin, "vault", ClientSettings{RedirectURIs: vault.RedirectURIs, Poke: "https://vault.example.com/poke"})
	isErr(t, "an oidc app's poke", err, ErrPoke)
}
