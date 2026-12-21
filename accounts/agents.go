package accounts

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// AI agents (MCP clients) connected to an account by OAuth, per the MCP authorization spec of 2026-07-28: the app is
// its own authorization server. A client names itself with the URL of its metadata document (no registration), its
// person allows it on a page of the app, and it swaps the code for tokens good on this app's MCP server alone.

// MCPPath is where the app serves MCP; the tokens are for AppURL + MCPPath.
const MCPPath = "/mcp"

const (
	// AgentTokenTTL is how long an access token lasts; AgentIdleTTL how long a connection lasts unused.
	AgentTokenTTL = time.Hour
	AgentIdleTTL  = 30 * 24 * time.Hour
	// agentCodeTTL is how long the client has to swap the code its person's yes gave.
	agentCodeTTL = time.Minute
	// agentRefreshGrace is how long a refresh token still works once used: two processes of one client refresh at
	// once, or an answer is lost. Later, it was copied.
	agentRefreshGrace = 30 * time.Second
	// Longer than any real client's; what a request sends isn't kept without bound.
	maxAgentURL   = 2048
	maxAgentState = 4096
)

var (
	ErrAgentRequest = Coded(ErrInvalid, CodeAgentRequest, "this connection request is not valid: start again from the agent")
	ErrAgentClient  = Coded(ErrInvalid, CodeAgentClient, "the agent couldn't be identified: its description can't be read or doesn't match")
)

// ErrAgentGrant is a code or refresh token that gives nothing: unknown, used, expired, another client's, or its
// connection gone (OAuth's invalid_grant).
var ErrAgentGrant = errors.New("code or refresh token unknown, used, expired or revoked")

// AgentToken is an access or refresh token of a connected agent, as stored.
type AgentToken struct {
	TokenHash string
	AgentID   string
	Refresh   bool
	ExpiresAt time.Time
	// UsedAt is when a refresh token was swapped for new tokens.
	UsedAt *time.Time
}

// AgentRepo keeps the connected agents and their tokens, when the app has an MCP server (Options.Agents);
// accountstest.RunAgents is what each must pass. An account's agents go with it (Repo.DeleteUser), and with its
// sessions in the same write (Repo.DeleteUserSessions, whatever session it keeps): what signs an account out
// everywhere, a ban or a new password, disconnects its agents.
type AgentRepo interface {
	// CreateAgent stores a, and forgets the expired agents of every account.
	CreateAgent(ctx context.Context, a Agent) error
	// ListAgents returns the account's unexpired agents, newest first.
	ListAgents(ctx context.Context, userID string) ([]Agent, error)
	// DeleteAgent deletes one of the account's agents with its tokens and returns it, or returns ErrNotFound.
	DeleteAgent(ctx context.Context, userID, id string) (Agent, error)
	// AddAgentTokens stores tokens of agent id, which now lasts until until, and forgets its expired ones;
	// ErrNotFound when the agent is gone or expired.
	AddAgentTokens(ctx context.Context, id string, until time.Time, tokens ...AgentToken) error
	// GetAgentToken returns the unexpired token of tokenHash and its unexpired agent, or ErrNotFound.
	GetAgentToken(ctx context.Context, tokenHash string) (AgentToken, Agent, error)
	// UseAgentToken records that a refresh token was used at at; the first use stays.
	UseAgentToken(ctx context.Context, tokenHash string, at time.Time) error
	// TouchAgent records that the agent was used at at.
	TouchAgent(ctx context.Context, id string, at time.Time) error
}

// agentCode is a yes waiting for its client to swap it for tokens.
type agentCode struct {
	agent       Agent
	redirectURI string
	challenge   string
}

// AgentTokenRequest is a token request's form: a code's exchange (Code, RedirectURI, Verifier) or a RefreshToken's.
type AgentTokenRequest struct {
	ClientID, Code, RedirectURI, Verifier, RefreshToken, Resource string
}

// AgentTokens are the tokens a client gets, shown this once.
type AgentTokens struct {
	Access, Refresh string
	Scopes          []string
}

// AgentIssuer is the authorization server's issuer (the app's URL) and the scopes it gives.
func (s *Service[U]) AgentIssuer() (issuer string, scopes []string) {
	return s.opts.AppURL, s.opts.AgentScopes
}

// AgentConsent is what the consent page shows of r: who asks, where the answer goes, and what for.
func (s *Service[U]) AgentConsent(ctx context.Context, r AgentRequest) (AgentConsent, error) {
	if s.opts.Agents == nil {
		return AgentConsent{}, ErrNotFound
	}
	redirect, err := url.Parse(r.RedirectURI)
	asked := s.agentScopes(r.Scope)
	if err != nil || r.ResponseType != "code" || r.CodeChallengeMethod != "S256" || len(r.CodeChallenge) != 43 ||
		len(r.RedirectURI) > maxAgentURL || len(r.State) > maxAgentState || !s.agentResource(r.Resource) || len(asked) == 0 {
		return AgentConsent{}, ErrAgentRequest
	}
	name, err := s.agentClient(ctx, r.ClientID, r.RedirectURI)
	if err != nil {
		return AgentConsent{}, err
	}
	id, _ := url.Parse(r.ClientID)
	return AgentConsent{Name: name, Host: id.Host, RedirectHost: redirect.Hostname(), Local: isLoopback(redirect.Hostname()), Scopes: asked}, nil
}

// AnswerAgent is me's answer to r: the scopes granted, among those asked, or none to refuse. It returns where to send
// the browser, back to the client.
func (s *Service[U]) AnswerAgent(ctx context.Context, me U, r AgentRequest, granted []string) (string, error) {
	c, err := s.AgentConsent(ctx, r)
	if err != nil {
		return "", err
	}
	answer := url.Values{"iss": {s.opts.AppURL}}
	if r.State != "" {
		answer.Set("state", r.State)
	}
	if len(granted) == 0 {
		answer.Set("error", "access_denied")
		return withQuery(r.RedirectURI, answer), nil
	}
	scopes := slices.DeleteFunc(slices.Clone(c.Scopes), func(scope string) bool { return !slices.Contains(granted, scope) })
	if len(scopes) != len(granted) {
		return "", ErrAgentRequest
	}
	now, account := s.now(), s.acct(&me)
	// Stored now, for as long as its code: what ends the account's sessions before the exchange ends it too.
	a := Agent{ID: s.opts.NewID(), UserID: account.ID, ClientID: r.ClientID, Name: c.Name, Host: c.Host, Scopes: scopes,
		CreatedAt: now, ExpiresAt: now.Add(agentCodeTTL)}
	if err := s.opts.Agents.CreateAgent(ctx, a); err != nil {
		return "", err
	}
	s.Record(ctx, AuditEvent{Kind: AuditAgentConnected, Email: account.Email, Detail: a.Name + " (" + a.Host + ")"})
	code := randomToken(32)
	s.agentCodes.put(HashToken(code), agentCode{agent: a, redirectURI: r.RedirectURI, challenge: r.CodeChallenge}, a.ExpiresAt)
	answer.Set("code", code)
	return withQuery(r.RedirectURI, answer), nil
}

// AgentToken gives a client the tokens of r's code or refresh token, or ErrAgentGrant.
func (s *Service[U]) AgentToken(ctx context.Context, r AgentTokenRequest) (AgentTokens, error) {
	if s.opts.Agents == nil {
		return AgentTokens{}, ErrNotFound
	}
	if !s.agentResource(r.Resource) {
		return AgentTokens{}, ErrAgentGrant
	}
	exchange := s.exchangeAgentCode
	if r.RefreshToken != "" {
		exchange = s.refreshAgent
	}
	a, err := exchange(ctx, r)
	if err != nil {
		return AgentTokens{}, agentGone(err)
	}
	if _, err := s.agentUser(ctx, a); err != nil {
		return AgentTokens{}, agentGone(err)
	}
	t := AgentTokens{Access: randomToken(32), Refresh: randomToken(32), Scopes: a.Scopes}
	now := s.now()
	until := now.Add(AgentIdleTTL)
	return t, agentGone(s.opts.Agents.AddAgentTokens(ctx, a.ID, until,
		AgentToken{TokenHash: HashToken(t.Access), AgentID: a.ID, ExpiresAt: now.Add(AgentTokenTTL)},
		AgentToken{TokenHash: HashToken(t.Refresh), AgentID: a.ID, Refresh: true, ExpiresAt: until}))
}

// exchangeAgentCode uses up r's code, whether or not the rest of r is right: a stolen one gets one try.
func (s *Service[U]) exchangeAgentCode(_ context.Context, r AgentTokenRequest) (Agent, error) {
	c, _, ok := s.agentCodes.take(HashToken(r.Code))
	sum := sha256.Sum256([]byte(r.Verifier))
	if !ok || r.ClientID != c.agent.ClientID || r.RedirectURI != c.redirectURI || len(r.Verifier) < 43 || len(r.Verifier) > 128 ||
		subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(c.challenge)) != 1 {
		return Agent{}, ErrAgentGrant
	}
	return c.agent, nil
}

// refreshAgent uses r's refresh token. One coming back after agentRefreshGrace was copied: its agent is disconnected.
func (s *Service[U]) refreshAgent(ctx context.Context, r AgentTokenRequest) (Agent, error) {
	hash := HashToken(r.RefreshToken)
	t, a, err := s.opts.Agents.GetAgentToken(ctx, hash)
	if err != nil {
		return Agent{}, err
	}
	if !t.Refresh || a.ClientID != r.ClientID {
		return Agent{}, ErrAgentGrant
	}
	now := s.now()
	if t.UsedAt == nil {
		return a, s.opts.Agents.UseAgentToken(ctx, hash, now)
	}
	if now.Sub(*t.UsedAt) <= agentRefreshGrace {
		return a, nil
	}
	if _, err := s.opts.Agents.DeleteAgent(ctx, a.UserID, a.ID); err != nil {
		return Agent{}, err
	}
	if u, err := s.repo.GetUser(ctx, a.UserID); err == nil {
		s.Record(ctx, AuditEvent{Kind: AuditAgentTokenReused, Email: s.acct(&u).Email, Detail: a.Name + " (" + a.Host + ")"})
	}
	return Agent{}, ErrAgentGrant
}

// AuthenticateAgent is the account and agent of an access token, or ErrSignedOut. An agent is never an admin.
func (s *Service[U]) AuthenticateAgent(ctx context.Context, token string) (U, Agent, error) {
	var none U
	if token == "" || s.opts.Agents == nil {
		return none, Agent{}, ErrSignedOut
	}
	t, a, err := s.opts.Agents.GetAgentToken(ctx, HashToken(token))
	if errors.Is(err, ErrNotFound) || err == nil && t.Refresh {
		return none, Agent{}, ErrSignedOut
	}
	if err != nil {
		return none, Agent{}, err
	}
	u, err := s.agentUser(ctx, a)
	if err != nil {
		return none, Agent{}, err
	}
	if now := s.now(); a.LastUsedAt == nil || now.Sub(*a.LastUsedAt) >= touchInterval {
		// Only informs the agents list: not worth failing the request.
		if err := s.opts.Agents.TouchAgent(ctx, a.ID, now); err != nil {
			s.log.Warn("touch agent", "err", err)
		}
		a.LastUsedAt = &now
	}
	return u, a, nil
}

// agentUser is the account a acts for, without its admin group, while it may sign in: ErrSignedOut once it is gone or
// banned, here or by kipitid, or kipitid signed it out everywhere since.
func (s *Service[U]) agentUser(ctx context.Context, a Agent) (U, error) {
	var none U
	u, err := s.repo.GetUser(ctx, a.UserID)
	if errors.Is(err, ErrNotFound) {
		return none, ErrSignedOut
	}
	if err != nil {
		return none, err
	}
	account := s.acct(&u)
	if account.BannedAt != nil {
		return none, ErrSignedOut
	}
	if s.opts.Kipitid != nil {
		// To the microsecond, unlike a session, which is dated by a provider's whole seconds.
		if revoked, banned := s.opts.Kipitid.Synced(u); banned || revoked != nil && a.CreatedAt.Before(*revoked) {
			_, _ = s.opts.Agents.DeleteAgent(ctx, a.UserID, a.ID)
			return none, ErrSignedOut
		}
	}
	account.Groups = slices.DeleteFunc(slices.Clone(account.Groups), func(g string) bool { return g == GroupAdmin })
	return u, nil
}

// Agents are the agents connected to me.
func (s *Service[U]) Agents(ctx context.Context, me U) ([]Agent, error) {
	if s.opts.Agents == nil {
		return nil, ErrNotFound
	}
	return s.opts.Agents.ListAgents(ctx, s.acct(&me).ID)
}

// DisconnectAgent ends one of me's agents: its tokens stop working at once.
func (s *Service[U]) DisconnectAgent(ctx context.Context, me U, id string) error {
	if s.opts.Agents == nil {
		return ErrNotFound
	}
	a, err := s.opts.Agents.DeleteAgent(ctx, s.acct(&me).ID, id)
	if err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditAgentDisconnected, Email: s.acct(&me).Email, Detail: a.Name + " (" + a.Host + ")"})
	return nil
}

// agentScopes are the app's scopes among those asked, space-separated: all of them for none, no unknown one.
func (s *Service[U]) agentScopes(asked string) []string {
	want := strings.Fields(asked)
	if len(want) == 0 {
		return s.opts.AgentScopes
	}
	return slices.DeleteFunc(slices.Clone(s.opts.AgentScopes), func(scope string) bool { return !slices.Contains(want, scope) })
}

// agentResource is whether resource (RFC 8707) is this app's MCP server; a client that names none can only mean it.
func (s *Service[U]) agentResource(resource string) bool {
	return resource == "" || strings.TrimRight(resource, "/") == s.opts.AppURL+MCPPath
}

// agentClient is the name of the client whose metadata document is at id, which must list redirect.
func (s *Service[U]) agentClient(ctx context.Context, id, redirect string) (string, error) {
	u, err := url.Parse(id)
	if err != nil || len(id) > maxAgentURL || u.User != nil || strings.Contains(id, "#") || u.Path == "" || u.Path == "/" ||
		path.Clean(u.Path) != u.Path || !s.agentURL(u) {
		return "", ErrAgentClient
	}
	raw, err := s.opts.AgentDocument(ctx, id)
	if err != nil {
		s.log.Info("agent's description", "client", truncate(id, maxDetailBytes), "err", err)
		return "", ErrAgentClient
	}
	var doc struct {
		ClientID     string   `json:"client_id"`
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", ErrAgentClient
	}
	name := strings.TrimSpace(doc.ClientName)
	if doc.ClientID != id || name == "" || utf8.RuneCountInString(name) > MaxName ||
		!slices.ContainsFunc(doc.RedirectURIs, func(listed string) bool { return sameRedirect(listed, redirect) }) {
		return "", ErrAgentClient
	}
	return name, nil
}

// agentURL is whether a client's description may be at u: over HTTPS, or on this machine for an app itself run there
// (development, tests).
func (s *Service[U]) agentURL(u *url.URL) bool {
	app, err := url.Parse(s.opts.AppURL)
	return u.Scheme == "https" && u.Host != "" ||
		u.Scheme == "http" && isLoopback(u.Hostname()) && err == nil && isLoopback(app.Hostname())
}

// sameRedirect is whether the redirect URI asked is the one listed: the same, over HTTPS; on the person's own machine
// any port will do, as a native app takes the one it finds free (RFC 8252 7.3).
func sameRedirect(listed, asked string) bool {
	l, err := url.Parse(listed)
	a, err2 := url.Parse(asked)
	if err != nil || err2 != nil || a.User != nil || strings.Contains(asked, "#") {
		return false
	}
	if a.Scheme == "https" {
		return listed == asked
	}
	return a.Scheme == "http" && l.Scheme == "http" && isLoopback(a.Hostname()) && l.Hostname() == a.Hostname() &&
		l.EscapedPath() == a.EscapedPath() && l.RawQuery == a.RawQuery
}

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

// withQuery adds values to uri's query.
func withQuery(uri string, values url.Values) string {
	sep := "?"
	if strings.Contains(uri, "?") {
		sep = "&"
	}
	return uri + sep + values.Encode()
}

// agentGone is ErrAgentGrant for an agent, token or account that is gone, err otherwise.
func agentGone(err error) error {
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrSignedOut) {
		return ErrAgentGrant
	}
	return err
}
