package accountshttp_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountshttp"
)

const (
	agentID  = "https://agent.example/client.json"
	verifier = "a-verifier-of-at-least-forty-three-characters-0123"
)

// tool stands for an app's MCP server: it answers whose agent calls.
var tool = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	u, a, ok := accountshttp.AgentUser[user](r.Context())
	_, _ = fmt.Fprint(w, u.Email, " ", a.Scopes, " ", ok)
})

// newAgentApp is an app with an MCP server; repo is its store, made with it.
func newAgentApp(t *testing.T) *app {
	t.Helper()
	repo := &agentRepo{}
	a := newApp(t, config{http: accountshttp.Options[user]{Agents: tool}, opts: accounts.Options[user]{Agents: repo, AgentScopes: []string{"read", "write"},
		AgentDocument: func(context.Context, string) ([]byte, error) {
			return []byte(`{"client_id":"` + agentID + `","client_name":"Agent","redirect_uris":["http://localhost/cb"]}`), nil
		}}})
	repo.AgentRepo = a.repo
	return a
}

// agentRepo is the app's fake, which newApp makes after the options naming it.
type agentRepo struct{ accounts.AgentRepo }

func agentAsk() map[string]string {
	sum := sha256.Sum256([]byte(verifier))
	return map[string]string{"response_type": "code", "client_id": agentID, "redirect_uri": "http://localhost:7/cb", "state": "st",
		"scope": "read write", "resource": "http://example.com/mcp", "code_challenge": base64.RawURLEncoding.EncodeToString(sum[:]),
		"code_challenge_method": "S256"}
}

func (a *app) form(path string, f url.Values) *httptest.ResponseRecorder {
	return a.do(req{method: "POST", path: path, body: f.Encode(), header: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}})
}

func object(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return v
}

// An MCP client's whole way in, knowing only the server's URL: the 401, the metadata, the person's yes, the tokens.
func TestAgentConnects(t *testing.T) {
	a := newAgentApp(t)
	session := a.setUp(t)
	w := a.do(req{method: "POST", path: "/mcp", body: "{}"})
	challenge := w.Header().Get("WWW-Authenticate")
	if w.Code != http.StatusUnauthorized || challenge != `Bearer resource_metadata="http://example.com/.well-known/oauth-protected-resource/mcp", scope="read write"` {
		t.Fatalf("%d %s", w.Code, challenge)
	}
	for _, p := range []string{"/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-protected-resource"} {
		m := object(t, a.do(req{method: "GET", path: p}))
		if m["resource"] != "http://example.com/mcp" || fmt.Sprint(m["authorization_servers"]) != "[http://example.com]" {
			t.Errorf("%s: %v", p, m)
		}
	}
	m := object(t, a.do(req{method: "GET", path: "/.well-known/oauth-authorization-server"}))
	if m["issuer"] != "http://example.com" || m["authorization_endpoint"] != "http://example.com/connect-agent" || m["client_id_metadata_document_supported"] != true ||
		fmt.Sprint(m["code_challenge_methods_supported"]) != "[S256]" || m["registration_endpoint"] != nil {
		t.Errorf("authorization server: %v", m)
	}
	token := strings.TrimPrefix(m["token_endpoint"].(string), "http://example.com")

	ask, _ := json.Marshal(agentAsk())
	c := object(t, a.do(req{method: "POST", path: "/api/me/agents/consent", body: string(ask), cookie: session}))
	if c["name"] != "Agent" || c["host"] != "agent.example" || c["local"] != true {
		t.Errorf("consent: %v", c)
	}
	to := object(t, a.do(req{method: "POST", path: "/api/me/agents", body: `{"request":` + string(ask) + `,"scopes":["read"]}`, cookie: session}))
	u, _ := url.Parse(to["redirect"].(string))
	w = a.form(token, url.Values{"grant_type": {"authorization_code"}, "client_id": {agentID}, "code": {u.Query().Get("code")},
		"redirect_uri": {"http://localhost:7/cb"}, "code_verifier": {verifier}, "resource": {"http://example.com/mcp"}})
	tokens := object(t, w)
	if tokens["token_type"] != "Bearer" || tokens["scope"] != "read" || tokens["expires_in"] != 3600.0 || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("tokens: %v", tokens)
	}
	tokens = object(t, a.form(token, url.Values{"grant_type": {"refresh_token"}, "client_id": {agentID}, "refresh_token": {tokens["refresh_token"].(string)}}))
	bearer := map[string]string{"Authorization": "Bearer " + tokens["access_token"].(string)}
	if w := a.do(req{method: "POST", path: "/mcp", body: "{}", header: bearer}); w.Body.String() != "admin@b.c [read] true" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want(t, "an agent's token on the API", a.do(req{method: "GET", path: "/api/me", header: bearer}), http.StatusUnauthorized, "signed_out")
	want(t, "a session on /mcp", a.do(req{method: "POST", path: "/mcp", body: "{}", cookie: session}), http.StatusUnauthorized, "signed_out")
	want(t, "from another site", a.do(req{method: "POST", path: "/mcp", body: "{}", header: map[string]string{"Authorization": bearer["Authorization"],
		"Origin": "https://evil.example"}}), http.StatusForbidden, "cross_origin")

	var list []accounts.Agent
	if w := a.do(req{method: "GET", path: "/api/me/agents", cookie: session}); json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 1 {
		t.Fatalf("agents: %s", w.Body)
	}
	if w := a.do(req{method: "DELETE", path: "/api/me/agents/" + list[0].ID, cookie: session}); w.Code != http.StatusNoContent {
		t.Fatalf("disconnect: %d %s", w.Code, w.Body)
	}
	w = a.do(req{method: "POST", path: "/mcp", body: "{}", header: bearer})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Header().Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Errorf("disconnected: %d %v", w.Code, w.Header())
	}
}

func TestAgentTokenRefusals(t *testing.T) {
	a := newAgentApp(t)
	for name, c := range map[string]struct {
		form url.Values
		want string
	}{
		"no grant":        {url.Values{}, "unsupported_grant_type"},
		"another grant":   {url.Values{"grant_type": {"client_credentials"}}, "unsupported_grant_type"},
		"unknown code":    {url.Values{"grant_type": {"authorization_code"}, "code": {"x"}}, "invalid_grant"},
		"no refresh":      {url.Values{"grant_type": {"refresh_token"}}, "invalid_request"},
		"unknown refresh": {url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}}, "invalid_grant"},
	} {
		if w := a.form("/api/auth/agents/token", c.form); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"error":"`+c.want+`"`) {
			t.Errorf("%s: %d %s, want %s", name, w.Code, w.Body, c.want)
		}
	}
	if w := a.do(req{method: "POST", path: "/api/auth/agents/token", body: "%zz", header: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}); w.Code != http.StatusBadRequest {
		t.Errorf("unreadable form: %d", w.Code)
	}
	a.repo.Fail["GetAgentToken"] = true
	if w := a.form("/api/auth/agents/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"x"}}); w.Code != http.StatusInternalServerError {
		t.Errorf("storage down: %d %s", w.Code, w.Body)
	}
	a.repo.Fail = map[string]bool{}
	last := 0
	for range 30 {
		last = a.form("/api/auth/agents/token", url.Values{}).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("refused over and over: %d", last)
	}
}

// Each consent fetches a URL its person names: an account can't have the server do it without bound.
func TestAgentConsentLimit(t *testing.T) {
	a := newAgentApp(t)
	session := a.setUp(t)
	ask, _ := json.Marshal(agentAsk())
	r := req{method: "POST", path: "/api/me/agents/consent", body: string(ask), cookie: session}
	for range 30 {
		object(t, a.do(r))
	}
	want(t, "the 31st", a.do(r), http.StatusTooManyRequests, "too_many_attempts")
	want(t, "no body", a.do(req{method: "POST", path: r.path, cookie: session}), http.StatusBadRequest, "invalid_body")
}

func TestAgentDocument(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.Handle("/moved", http.RedirectHandler("/ok", http.StatusFound))
	mux.HandleFunc("/huge", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 65<<10)) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	local := accountshttp.AgentDocument("http://localhost:8080")
	if b, err := local(ctx, srv.URL+"/ok"); err != nil || string(b) != "{}" {
		t.Errorf("an app on this machine: %q, %v", b, err)
	}
	for _, p := range []string{"/moved", "/huge", "/none"} {
		if _, err := local(ctx, srv.URL+p); err == nil {
			t.Errorf("%s fetched", p)
		}
	}
	if _, err := local(ctx, "http://[/"); err == nil {
		t.Error("an unreadable URL fetched")
	}
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	deployed := accountshttp.AgentDocument("https://app.example")
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]", "[::ffff:127.0.0.1]", "0.0.0.0", "10.0.0.1", "172.17.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "[fd00::1]", "[fe80::1]", "[64:ff9b::7f00:1]", "224.0.0.1", "[2002:7f00:1::]"} {
		if _, err := deployed(ctx, "http://"+host+port+"/ok"); err == nil || !strings.Contains(err.Error(), "not a public address") {
			t.Errorf("%s: %v", host, err)
		}
	}
	if _, err := local(ctx, "http://192.168.1.1"+port+"/ok"); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Errorf("an app on this machine reaches the network: %v", err)
	}
}
