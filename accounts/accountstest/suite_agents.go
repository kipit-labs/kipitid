package accountstest

import (
	"slices"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// RunAgents checks what every accounts.AgentRepo must do, with the Repo it shares a store with (Fixture.Repo is both):
// for an app with an MCP server, beside Run.
func RunAgents[U any](t *testing.T, newRepo func(t *testing.T) Fixture[U]) {
	t.Run("agents", func(t *testing.T) { runAgents(t, newRepo(t)) })
	t.Run("agent tokens", func(t *testing.T) { runAgentTokens(t, newRepo(t)) })
	t.Run("agents end with their account's sessions", func(t *testing.T) { runAgentsEnd(t, newRepo(t)) })
}

func agentsOf[U any](t *testing.T, fx Fixture[U]) accounts.AgentRepo {
	t.Helper()
	r, ok := fx.Repo.(accounts.AgentRepo)
	if !ok {
		t.Fatal("Fixture.Repo is no accounts.AgentRepo")
	}
	return r
}

// connect stores an agent of userID made at at, lasting an hour from now.
func connect[U any](t *testing.T, fx Fixture[U], userID string, at time.Time) accounts.Agent {
	t.Helper()
	a := accounts.Agent{ID: fx.id(), UserID: userID, ClientID: "https://agent.example/client.json", Name: "Agent", Host: "agent.example",
		Scopes: []string{"read", "write"}, CreatedAt: at, ExpiresAt: time.Now().Add(time.Hour)}
	if err := agentsOf(t, fx).CreateAgent(ctx, a); err != nil {
		t.Fatalf("CreateAgent = %v", err)
	}
	return a
}

func ids(t *testing.T, r accounts.AgentRepo, userID string) []string {
	t.Helper()
	list, err := r.ListAgents(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func runAgents[U any](t *testing.T, fx Fixture[U]) {
	r := agentsOf(t, fx)
	ana, bo := create(t, fx, "ana@example.com", "Ana"), create(t, fx, "bo@example.com", "Bo")
	now := time.Now()
	old, recent, bos := connect(t, fx, ana.ID, now.Add(-time.Hour)), connect(t, fx, ana.ID, now), connect(t, fx, bo.ID, now)
	if got := ids(t, r, ana.ID); !slices.Equal(got, []string{recent.ID, old.ID}) {
		t.Errorf("ListAgents = %v, want newest first %v", got, []string{recent.ID, old.ID})
	}
	used := now.Add(time.Minute)
	if err := r.TouchAgent(ctx, old.ID, used); err != nil {
		t.Fatal(err)
	}
	list, _ := r.ListAgents(ctx, ana.ID)
	got := list[1]
	if got.UserID != ana.ID || got.ClientID != old.ClientID || got.Name != old.Name || got.Host != old.Host || !slices.Equal(got.Scopes, old.Scopes) ||
		!near(got.CreatedAt, old.CreatedAt) || !near(got.ExpiresAt, old.ExpiresAt) || got.LastUsedAt == nil || !near(*got.LastUsedAt, used) {
		t.Errorf("agent = %+v, want %+v used at %v", got, old, used)
	}
	if list[0].LastUsedAt != nil {
		t.Errorf("an agent never used: %v", list[0].LastUsedAt)
	}

	_, err := r.DeleteAgent(ctx, ana.ID, bos.ID)
	is(t, "deleting someone else's agent", err, accounts.ErrNotFound)
	if a, err := r.DeleteAgent(ctx, ana.ID, old.ID); err != nil || a.Name != old.Name {
		t.Errorf("DeleteAgent = %+v, %v", a, err)
	}
	if err := r.AddAgentTokens(ctx, recent.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := ids(t, r, ana.ID); len(got) != 0 {
		t.Errorf("an expired agent is listed: %v", got)
	}
	if got := ids(t, r, bo.ID); !slices.Equal(got, []string{bos.ID}) {
		t.Errorf("the other account's agents = %v", got)
	}
}

func near(a, b time.Time) bool { return a.Sub(b).Abs() < time.Millisecond }

func runAgentTokens[U any](t *testing.T, fx Fixture[U]) {
	r := agentsOf(t, fx)
	ana := create(t, fx, "ana@example.com", "Ana")
	a := connect(t, fx, ana.ID, time.Now())
	soon, until := time.Now().Add(time.Minute), time.Now().Add(2*time.Hour)
	if err := r.AddAgentTokens(ctx, a.ID, until, accounts.AgentToken{TokenHash: "access", AgentID: a.ID, ExpiresAt: soon},
		accounts.AgentToken{TokenHash: "refresh", AgentID: a.ID, Refresh: true, ExpiresAt: until},
		accounts.AgentToken{TokenHash: "expired", AgentID: a.ID, ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	tok, agent, err := r.GetAgentToken(ctx, "access")
	if err != nil || tok.Refresh || tok.UsedAt != nil || tok.AgentID != a.ID || !near(tok.ExpiresAt, soon) || agent.ID != a.ID ||
		agent.UserID != ana.ID || !near(agent.ExpiresAt, until) {
		t.Errorf("GetAgentToken = %+v, %+v, %v", tok, agent, err)
	}
	for _, h := range []string{"expired", "unknown", ""} {
		_, _, err := r.GetAgentToken(ctx, h)
		is(t, "token "+h, err, accounts.ErrNotFound)
	}

	first := time.Now()
	for _, at := range []time.Time{first, first.Add(time.Minute)} {
		if err := r.UseAgentToken(ctx, "refresh", at); err != nil {
			t.Fatal(err)
		}
	}
	if tok, _, err := r.GetAgentToken(ctx, "refresh"); err != nil || !tok.Refresh || tok.UsedAt == nil || !near(*tok.UsedAt, first) {
		t.Errorf("a refresh token used twice = %+v, %v, want used at the first", tok, err)
	}

	is(t, "tokens of no agent", r.AddAgentTokens(ctx, fx.id(), until), accounts.ErrNotFound)
	if err := r.AddAgentTokens(ctx, a.ID, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, _, err = r.GetAgentToken(ctx, "access")
	is(t, "a token of an expired agent", err, accounts.ErrNotFound)
	is(t, "tokens of an expired agent", r.AddAgentTokens(ctx, a.ID, until), accounts.ErrNotFound)
}

func runAgentsEnd[U any](t *testing.T, fx Fixture[U]) {
	r := agentsOf(t, fx)
	for name, end := range map[string]func(userID string) error{
		"DeleteAgent": func(id string) error {
			_, err := r.DeleteAgent(ctx, id, ids(t, r, id)[0])
			return err
		},
		"DeleteUserSessions":             func(id string) error { return fx.Repo.DeleteUserSessions(ctx, id, "") },
		"DeleteUserSessions keeping one": func(id string) error { return fx.Repo.DeleteUserSessions(ctx, id, accounts.HashToken("kept")) },
		"DeleteUser":                     func(id string) error { return fx.Repo.DeleteUser(ctx, id) },
	} {
		u, other := create(t, fx, fx.id()+"@example.com", "Ana"), create(t, fx, fx.id()+"@example.com", "Bo")
		a, b := connect(t, fx, u.ID, time.Now()), connect(t, fx, other.ID, time.Now())
		until := time.Now().Add(time.Hour)
		mine, theirs := fx.id(), fx.id()
		if err := r.AddAgentTokens(ctx, a.ID, until, accounts.AgentToken{TokenHash: mine, AgentID: a.ID, ExpiresAt: until}); err != nil {
			t.Fatal(err)
		}
		if err := r.AddAgentTokens(ctx, b.ID, until, accounts.AgentToken{TokenHash: theirs, AgentID: b.ID, ExpiresAt: until}); err != nil {
			t.Fatal(err)
		}
		if err := end(u.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		_, _, err := r.GetAgentToken(ctx, mine)
		is(t, "a token after "+name, err, accounts.ErrNotFound)
		is(t, "new tokens after "+name, r.AddAgentTokens(ctx, a.ID, until), accounts.ErrNotFound)
		if got := ids(t, r, u.ID); len(got) != 0 {
			t.Errorf("agents after %s = %v", name, got)
		}
		if _, _, err := r.GetAgentToken(ctx, theirs); err != nil {
			t.Errorf("%s ended someone else's agent: %v", name, err)
		}
	}
}
