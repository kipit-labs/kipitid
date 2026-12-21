package accounts_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/accounts/accountstest"
)

const (
	agentID       = "https://agent.example/oauth/client.json"
	agentRedirect = "http://localhost/callback"
	verifier      = "a-verifier-of-at-least-forty-three-characters-0123"
)

type document struct {
	ClientID     string   `json:"client_id"`
	ClientName   string   `json:"client_name"`
	RedirectURIs []string `json:"redirect_uris"`
}

// agentEnv is an app with an MCP server, and the documents its clients publish.
type agentEnv struct {
	*env
	docs map[string]any
	k    *accountstest.Kipitid[user]
	me   user
}

func newAgentEnv(t *testing.T) *agentEnv {
	t.Helper()
	c := accountstest.NewClock()
	e := &agentEnv{env: &env{repos: accountstest.NewFake(account, c.Now), clock: c, mailer: &accountstest.Mailer{}},
		docs: map[string]any{agentID: document{agentID, "Agent", []string{agentRedirect, "https://agent.example/cb?x=1"}}}}
	e.k = accountstest.NewKipitid(e.repos)
	e.svc = accounts.New[user](e.repos, accounts.Options[user]{Account: account, Hasher: accountstest.Hasher{}, Now: c.Now, Name: "app",
		Usernames: true, SetupToken: "setup", AppURL: "https://id.example/", Kipitid: e.k,
		Agents: e.repos, AgentScopes: []string{"read", "write"}, AgentDocument: func(_ context.Context, url string) ([]byte, error) {
			d, ok := e.docs[url]
			if !ok {
				return nil, errors.New("no such document")
			}
			if s, ok := d.(string); ok {
				return []byte(s), nil
			}
			return json.Marshal(d)
		}})
	if err := e.svc.InitAuth(ctx); err != nil {
		t.Fatal(err)
	}
	e.me = e.admin(t)
	return e
}

func agentRequest(change func(*accounts.AgentRequest)) accounts.AgentRequest {
	sum := sha256.Sum256([]byte(verifier))
	r := accounts.AgentRequest{ResponseType: "code", ClientID: agentID, RedirectURI: "http://localhost:43127/callback", State: "s&t",
		Scope: "read write", Resource: "https://id.example/mcp", CodeChallengeMethod: "S256",
		CodeChallenge: base64.RawURLEncoding.EncodeToString(sum[:])}
	if change != nil {
		change(&r)
	}
	return r
}

// allow has me let the agent in for scopes, and returns the request exchanging the code it got.
func (e *agentEnv) allow(t *testing.T, scopes ...string) accounts.AgentTokenRequest {
	t.Helper()
	to, err := e.svc.AnswerAgent(ctx, e.me, agentRequest(nil), scopes)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(to)
	q := u.Query()
	if u.Host != "localhost:43127" || u.Path != "/callback" || q.Get("state") != "s&t" || q.Get("iss") != "https://id.example" || q.Get("code") == "" {
		t.Fatalf("sent to %s", to)
	}
	return accounts.AgentTokenRequest{ClientID: agentID, Code: q.Get("code"), RedirectURI: "http://localhost:43127/callback", Verifier: verifier,
		Resource: "https://id.example/mcp"}
}

func (e *agentEnv) connect(t *testing.T, scopes ...string) accounts.AgentTokens {
	t.Helper()
	tokens, err := e.svc.AgentToken(ctx, e.allow(t, scopes...))
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func refresh(token string) accounts.AgentTokenRequest {
	return accounts.AgentTokenRequest{ClientID: agentID, RefreshToken: token}
}

// An agent let in acts as its person, for the scopes granted, never as an admin; its person sees it, and disconnects it.
func TestAgentConnects(t *testing.T) {
	e := newAgentEnv(t)
	c, err := e.svc.AgentConsent(ctx, agentRequest(nil))
	if err != nil || c.Name != "Agent" || c.Host != "agent.example" || c.RedirectHost != "localhost" || !c.Local || !slices.Equal(c.Scopes, []string{"read", "write"}) {
		t.Fatalf("consent = %+v, %v", c, err)
	}
	tokens := e.connect(t, "read")
	u, a, err := e.svc.AuthenticateAgent(ctx, tokens.Access)
	if err != nil || u.ID != e.me.ID || u.IsAdmin() || !slices.Equal(a.Scopes, []string{"read"}) || !slices.Equal(tokens.Scopes, []string{"read"}) {
		t.Fatalf("authenticated %+v, %+v, %v", u, a, err)
	}
	if !e.me.IsAdmin() || !hasKind(e.repos.Events(), accounts.AuditAgentConnected, "Agent (agent.example)") {
		t.Errorf("admin %v, audit %v", e.me.IsAdmin(), e.repos.Kinds())
	}
	for what, token := range map[string]string{"none": "", "unknown": "x", "the refresh token": tokens.Refresh} {
		_, _, err := e.svc.AuthenticateAgent(ctx, token)
		is(t, what, err, accounts.ErrSignedOut)
	}
	if _, _, err := e.svc.Authenticate(ctx, tokens.Access); !errors.Is(err, accounts.ErrSignedOut) {
		t.Errorf("an agent's token is a session: %v", err)
	}
	list, err := e.svc.Agents(ctx, e.me)
	if err != nil || len(list) != 1 || list[0].LastUsedAt == nil {
		t.Fatalf("agents = %+v, %v", list, err)
	}
	is(t, "someone else's", e.svc.DisconnectAgent(ctx, user{}, a.ID), accounts.ErrNotFound)
	if err := e.svc.DisconnectAgent(ctx, e.me, a.ID); err != nil || !hasKind(e.repos.Events(), accounts.AuditAgentDisconnected, "Agent (agent.example)") {
		t.Fatalf("disconnect: %v, %v", err, e.repos.Kinds())
	}
	_, _, err = e.svc.AuthenticateAgent(ctx, tokens.Access)
	is(t, "disconnected", err, accounts.ErrSignedOut)
	_, err = e.svc.AgentToken(ctx, refresh(tokens.Refresh))
	is(t, "refresh once disconnected", err, accounts.ErrAgentGrant)
}

func TestAgentRefused(t *testing.T) {
	e := newAgentEnv(t)
	to, err := e.svc.AnswerAgent(ctx, e.me, agentRequest(nil), nil)
	if err != nil || !strings.Contains(to, "error=access_denied") || strings.Contains(to, "code=") {
		t.Fatalf("%s, %v", to, err)
	}
	if list, _ := e.svc.Agents(ctx, e.me); len(list) != 0 {
		t.Errorf("agents = %v", list)
	}
	_, err = e.svc.AnswerAgent(ctx, e.me, agentRequest(func(r *accounts.AgentRequest) { r.Scope = "read" }), []string{"read", "write"})
	is(t, "granting more than asked", err, accounts.ErrAgentRequest)
}

func TestAgentRequestChecks(t *testing.T) {
	type change = func(*accounts.AgentRequest)
	for name, c := range map[string]struct {
		change change
		want   error
	}{
		"any port":               {func(r *accounts.AgentRequest) { r.RedirectURI = "http://localhost:1/callback" }, nil},
		"https as listed":        {func(r *accounts.AgentRequest) { r.RedirectURI = "https://agent.example/cb?x=1" }, nil},
		"no scope is all":        {func(r *accounts.AgentRequest) { r.Scope = "" }, nil},
		"unknown scopes dropped": {func(r *accounts.AgentRequest) { r.Scope = "read offline_access" }, nil},
		"no resource":            {func(r *accounts.AgentRequest) { r.Resource = "" }, nil},
		"trailing slash":         {func(r *accounts.AgentRequest) { r.Resource = "https://id.example/mcp/" }, nil},
		"only unknown scopes":    {func(r *accounts.AgentRequest) { r.Scope = "admin" }, accounts.ErrAgentRequest},
		"another resource":       {func(r *accounts.AgentRequest) { r.Resource = "https://other.example/mcp" }, accounts.ErrAgentRequest},
		"token response":         {func(r *accounts.AgentRequest) { r.ResponseType = "token" }, accounts.ErrAgentRequest},
		"plain PKCE":             {func(r *accounts.AgentRequest) { r.CodeChallengeMethod = "plain" }, accounts.ErrAgentRequest},
		"no PKCE":                {func(r *accounts.AgentRequest) { r.CodeChallenge = "" }, accounts.ErrAgentRequest},
		"a huge state":           {func(r *accounts.AgentRequest) { r.State = strings.Repeat("x", 5000) }, accounts.ErrAgentRequest},
		"unreadable redirect":    {func(r *accounts.AgentRequest) { r.RedirectURI = "http://[" }, accounts.ErrAgentRequest},
		"another path":           {func(r *accounts.AgentRequest) { r.RedirectURI = "http://localhost:1/other" }, accounts.ErrAgentClient},
		"another loopback":       {func(r *accounts.AgentRequest) { r.RedirectURI = "http://127.0.0.1:1/callback" }, accounts.ErrAgentClient},
		"another host":           {func(r *accounts.AgentRequest) { r.RedirectURI = "http://evil.example/callback" }, accounts.ErrAgentClient},
		"https at another port":  {func(r *accounts.AgentRequest) { r.RedirectURI = "https://agent.example:444/cb?x=1" }, accounts.ErrAgentClient},
		"a fragment":             {func(r *accounts.AgentRequest) { r.RedirectURI = "http://localhost:1/callback#" }, accounts.ErrAgentClient},
		"a user":                 {func(r *accounts.AgentRequest) { r.RedirectURI = "http://evil@localhost:1/callback" }, accounts.ErrAgentClient},
		"a script":               {func(r *accounts.AgentRequest) { r.RedirectURI = "javascript:alert(1)" }, accounts.ErrAgentClient},
		"a plain id":             {func(r *accounts.AgentRequest) { r.ClientID = "agent" }, accounts.ErrAgentClient},
		"an id over http":        {func(r *accounts.AgentRequest) { r.ClientID = "http://agent.example/client.json" }, accounts.ErrAgentClient},
		"an id on loopback":      {func(r *accounts.AgentRequest) { r.ClientID = "http://localhost/client.json" }, accounts.ErrAgentClient},
		"an id with no path":     {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/" }, accounts.ErrAgentClient},
		"an id with dots":        {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/a/../oauth/client.json" }, accounts.ErrAgentClient},
		"no document":            {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/none.json" }, accounts.ErrAgentClient},
		"not JSON":               {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/html" }, accounts.ErrAgentClient},
		"another's document":     {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/copy.json" }, accounts.ErrAgentClient},
		"no name":                {func(r *accounts.AgentRequest) { r.ClientID = "https://agent.example/noname.json" }, accounts.ErrAgentClient},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAgentEnv(t)
			e.docs["https://agent.example/html"] = "<html>"
			e.docs["https://agent.example/copy.json"] = e.docs[agentID]
			e.docs["https://agent.example/noname.json"] = document{"https://agent.example/noname.json", " ", []string{agentRedirect}}
			if _, err := e.svc.AgentConsent(ctx, agentRequest(c.change)); !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
		})
	}
}

// A code works once, for its client, its redirect and its verifier, within a minute.
func TestAgentCode(t *testing.T) {
	for name, change := range map[string]func(*agentEnv, *accounts.AgentTokenRequest){
		"another client":    func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.ClientID = "https://other.example/c.json" },
		"another redirect":  func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.RedirectURI = "http://localhost:1/callback" },
		"another verifier":  func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.Verifier = strings.Repeat("x", 43) },
		"a short verifier":  func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.Verifier = "short" },
		"another resource":  func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.Resource = "https://other.example/mcp" },
		"another code":      func(_ *agentEnv, r *accounts.AgentTokenRequest) { r.Code = "x" },
		"too late":          func(e *agentEnv, _ *accounts.AgentTokenRequest) { e.clock.Advance(time.Minute) },
		"signed out since":  func(e *agentEnv, _ *accounts.AgentTokenRequest) { _ = e.repos.DeleteUserSessions(ctx, e.me.ID, "") },
		"banned at kipitid": func(e *agentEnv, _ *accounts.AgentTokenRequest) { e.k.Ban(e.me.ID, true) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newAgentEnv(t)
			r := e.allow(t, "read")
			change(e, &r)
			_, err := e.svc.AgentToken(ctx, r)
			is(t, name, err, accounts.ErrAgentGrant)
		})
	}
	e := newAgentEnv(t)
	r := e.allow(t, "read")
	if _, err := e.svc.AgentToken(ctx, r); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.AgentToken(ctx, r)
	is(t, "a code used twice", err, accounts.ErrAgentGrant)
}

// An access token lasts an hour, a connection as long as it is used; a refresh token used twice at once is two
// processes of the agent, used again later a copy, which disconnects it.
func TestAgentRefresh(t *testing.T) {
	e := newAgentEnv(t)
	first := e.connect(t, "read")
	e.clock.Advance(accounts.AgentTokenTTL)
	_, _, err := e.svc.AuthenticateAgent(ctx, first.Access)
	is(t, "an access token after an hour", err, accounts.ErrSignedOut)
	last := first
	for range 3 { // past AgentIdleTTL in all
		e.clock.Advance(20 * 24 * time.Hour)
		if last, err = e.svc.AgentToken(ctx, refresh(last.Refresh)); err != nil {
			t.Fatal(err)
		}
	}
	r := refresh(last.Refresh)
	r.ClientID = "https://other.example/c.json"
	_, err = e.svc.AgentToken(ctx, r)
	is(t, "another client's refresh", err, accounts.ErrAgentGrant)
	_, err = e.svc.AgentToken(ctx, refresh(last.Access))
	is(t, "an access token as a refresh", err, accounts.ErrAgentGrant)

	one, err := e.svc.AgentToken(ctx, refresh(last.Refresh))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(20 * time.Second)
	two, err := e.svc.AgentToken(ctx, refresh(last.Refresh))
	if err != nil {
		t.Fatalf("two processes refreshing at once: %v", err)
	}
	for _, token := range []string{one.Access, two.Access} {
		if _, _, err := e.svc.AuthenticateAgent(ctx, token); err != nil {
			t.Error(err)
		}
	}
	e.clock.Advance(time.Minute)
	_, err = e.svc.AgentToken(ctx, refresh(last.Refresh))
	is(t, "a refresh token coming back", err, accounts.ErrAgentGrant)
	_, _, err = e.svc.AuthenticateAgent(ctx, two.Access)
	is(t, "the agent copied", err, accounts.ErrSignedOut)
	if !hasKind(e.repos.Events(), accounts.AuditAgentTokenReused, "Agent (agent.example)") {
		t.Errorf("audit %v", e.repos.Kinds())
	}

	idle := e.connect(t, "read")
	e.clock.Advance(accounts.AgentIdleTTL)
	_, err = e.svc.AgentToken(ctx, refresh(idle.Refresh))
	is(t, "unused too long", err, accounts.ErrAgentGrant)
}

// What signs the account out everywhere disconnects its agents: here, or at kipitid.
func TestAgentEndsWithAccount(t *testing.T) {
	for name, end := range map[string]func(*agentEnv, user) error{
		"banned":     func(e *agentEnv, u user) error { return e.svc.Ban(ctx, e.me, u.ID, "spam") },
		"signed out": func(e *agentEnv, u user) error { return e.svc.RevokeUserSessions(ctx, e.me, u.ID) },
		"deleted":    func(e *agentEnv, u user) error { return e.svc.DeleteUser(ctx, e.me, u.ID) },
		"new password": func(e *agentEnv, u user) error {
			return e.svc.ChangePassword(ctx, u, accounts.Session{}, pw, "another password")
		},
		"banned by a write that left the agents": func(e *agentEnv, u user) error {
			at := e.clock.Now()
			return e.repos.SetBan(ctx, u.ID, &at, "spam")
		},
		"banned at kipitid": func(e *agentEnv, u user) error { e.k.Ban(u.ID, true); return nil },
		"signed out everywhere at kipitid": func(e *agentEnv, u user) error {
			e.k.SignOutEverywhere(u.ID, e.clock.Now().Add(time.Second))
			return nil
		},
		"signed out everywhere at kipitid within the second": func(e *agentEnv, u user) error {
			e.k.SignOutEverywhere(u.ID, e.clock.Now().Add(time.Millisecond))
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAgentEnv(t)
			bo, _ := e.member(t, e.me, "bo@example.com", "Bo")
			admin := e.me
			e.me = bo
			tokens := e.connect(t, "read")
			e.me = admin
			if err := end(e, bo); err != nil {
				t.Fatal(err)
			}
			_, _, err := e.svc.AuthenticateAgent(ctx, tokens.Access)
			is(t, name, err, accounts.ErrSignedOut)
			_, err = e.svc.AgentToken(ctx, refresh(tokens.Refresh))
			is(t, name+", refreshing", err, accounts.ErrAgentGrant)
		})
	}
}

// A store failing is the caller's to see, never a refusal; one failing to note the use fails nothing.
func TestAgentStorageDown(t *testing.T) {
	e := newAgentEnv(t)
	tokens := e.connect(t, "read")
	e.repos.Fail["TouchAgent"] = true
	if _, _, err := e.svc.AuthenticateAgent(ctx, tokens.Access); err != nil {
		t.Errorf("touch down: %v", err)
	}
	for _, method := range []string{"GetAgentToken", "GetUser"} {
		e.repos.Fail = map[string]bool{method: true}
		_, _, err := e.svc.AuthenticateAgent(ctx, tokens.Access)
		is(t, method, err, accountstest.ErrStorage)
	}
	for _, method := range []string{"GetAgentToken", "UseAgentToken", "AddAgentTokens"} {
		e.repos.Fail = map[string]bool{method: true}
		_, err := e.svc.AgentToken(ctx, refresh(tokens.Refresh))
		is(t, "refresh, "+method, err, accountstest.ErrStorage)
		e.clock.Advance(time.Second)
	}
	e.repos.Fail = map[string]bool{"DeleteAgent": true}
	e.clock.Advance(time.Minute)
	_, err := e.svc.AgentToken(ctx, refresh(tokens.Refresh))
	is(t, "a reuse, DeleteAgent", err, accountstest.ErrStorage)
	e.repos.Fail = map[string]bool{"CreateAgent": true}
	_, err = e.svc.AnswerAgent(ctx, e.me, agentRequest(nil), []string{"read"})
	is(t, "CreateAgent", err, accountstest.ErrStorage)
}

// An app without an MCP server has none of it.
func TestAgentsOff(t *testing.T) {
	e := newEnv(t, false, accounts.Options[user]{})
	me := e.admin(t)
	_, err := e.svc.AgentConsent(ctx, agentRequest(nil))
	is(t, "consent", err, accounts.ErrNotFound)
	_, err = e.svc.AgentToken(ctx, refresh("x"))
	is(t, "token", err, accounts.ErrNotFound)
	_, err = e.svc.Agents(ctx, me)
	is(t, "list", err, accounts.ErrNotFound)
	is(t, "disconnect", e.svc.DisconnectAgent(ctx, me, "x"), accounts.ErrNotFound)
	_, _, err = e.svc.AuthenticateAgent(ctx, "x")
	is(t, "authenticate", err, accounts.ErrSignedOut)
	defer func() {
		if recover() == nil {
			t.Error("Agents without its scopes and documents")
		}
	}()
	newEnv(t, false, accounts.Options[user]{Agents: e.repos})
}
