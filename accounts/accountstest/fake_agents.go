package accountstest

import (
	"context"
	"slices"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

var _ accounts.AgentRepo = (*Fake[struct{}])(nil)

// dropAgents forgets the agents that match, and their tokens; callers hold mu.
func (f *Fake[U]) dropAgents(match func(accounts.Agent) bool) {
	for id, a := range f.agents {
		if match(a) {
			delete(f.agents, id)
			f.dropTokens(func(t accounts.AgentToken) bool { return t.AgentID == id })
		}
	}
}

func (f *Fake[U]) dropTokens(match func(accounts.AgentToken) bool) {
	for h, t := range f.agentTokens {
		if match(t) {
			delete(f.agentTokens, h)
		}
	}
}

func (f *Fake[U]) CreateAgent(_ context.Context, a accounts.Agent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("CreateAgent"); err != nil {
		return err
	}
	f.dropAgents(func(a accounts.Agent) bool { return !a.ExpiresAt.After(f.now()) })
	f.agents[a.ID] = a
	return nil
}

func (f *Fake[U]) ListAgents(_ context.Context, userID string) ([]accounts.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []accounts.Agent{}
	for _, a := range f.agents {
		if a.UserID == userID && a.ExpiresAt.After(f.now()) {
			out = append(out, a)
		}
	}
	slices.SortFunc(out, func(a, b accounts.Agent) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out, f.err("ListAgents")
}

func (f *Fake[U]) DeleteAgent(_ context.Context, userID, id string) (accounts.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("DeleteAgent"); err != nil {
		return accounts.Agent{}, err
	}
	a, ok := f.agents[id]
	if !ok || a.UserID != userID {
		return accounts.Agent{}, accounts.ErrNotFound
	}
	f.dropAgents(func(o accounts.Agent) bool { return o.ID == id })
	return a, nil
}

func (f *Fake[U]) AddAgentTokens(_ context.Context, id string, until time.Time, tokens ...accounts.AgentToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("AddAgentTokens"); err != nil {
		return err
	}
	a, ok := f.agents[id]
	if !ok || !a.ExpiresAt.After(f.now()) {
		return accounts.ErrNotFound
	}
	a.ExpiresAt = until
	f.agents[id] = a
	f.dropTokens(func(t accounts.AgentToken) bool { return t.AgentID == id && !t.ExpiresAt.After(f.now()) })
	for _, t := range tokens {
		f.agentTokens[t.TokenHash] = t
	}
	return nil
}

func (f *Fake[U]) GetAgentToken(_ context.Context, tokenHash string) (accounts.AgentToken, accounts.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.err("GetAgentToken"); err != nil {
		return accounts.AgentToken{}, accounts.Agent{}, err
	}
	t, ok := f.agentTokens[tokenHash]
	a := f.agents[t.AgentID]
	if !ok || !t.ExpiresAt.After(f.now()) || !a.ExpiresAt.After(f.now()) {
		return accounts.AgentToken{}, accounts.Agent{}, accounts.ErrNotFound
	}
	return t, a, nil
}

func (f *Fake[U]) UseAgentToken(_ context.Context, tokenHash string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.agentTokens[tokenHash]; ok && t.UsedAt == nil {
		t.UsedAt = &at
		f.agentTokens[tokenHash] = t
	}
	return f.err("UseAgentToken")
}

func (f *Fake[U]) TouchAgent(_ context.Context, id string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if a, ok := f.agents[id]; ok {
		a.LastUsedAt = &at
		f.agents[id] = a
	}
	return f.err("TouchAgent")
}
