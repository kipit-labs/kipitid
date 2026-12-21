package accountshttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

// The routes AI agents connect by (accounts/agents.go), per the MCP authorization spec of 2026-07-28.
const (
	protectedResourcePath   = "/.well-known/oauth-protected-resource"
	authorizationServerPath = "/.well-known/oauth-authorization-server"
	agentTokenPath          = "/api/auth/agents/token"
	// agentConsentPath is the app's page asking its person (the UI package's ConnectAgent), where a client sends the
	// browser: signed out, it signs in first.
	agentConsentPath = "/connect-agent"
)

// AgentPaths are the paths outside /api/ Mount serves with Options.Agents.
var AgentPaths = []string{accounts.MCPPath, protectedResourcePath, protectedResourcePath + accounts.MCPPath, authorizationServerPath}

func (s *Server[U]) protectedResource(w http.ResponseWriter, _ *http.Request) {
	issuer, scopes := s.svc.AgentIssuer()
	writeJSON(w, http.StatusOK, map[string]any{"resource": issuer + accounts.MCPPath, "authorization_servers": []string{issuer},
		"scopes_supported": scopes, "bearer_methods_supported": []string{"header"}})
}

func (s *Server[U]) authorizationServer(w http.ResponseWriter, _ *http.Request) {
	issuer, scopes := s.svc.AgentIssuer()
	writeJSON(w, http.StatusOK, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + agentConsentPath,
		"token_endpoint": issuer + agentTokenPath, "scopes_supported": scopes, "response_types_supported": []string{"code"},
		"grant_types_supported": []string{"authorization_code", "refresh_token"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"}, "client_id_metadata_document_supported": true,
		"authorization_response_iss_parameter_supported": true})
}

// agentToken is OAuth's token endpoint, with OAuth's own error JSON.
func (s *Server[U]) agentToken(w http.ResponseWriter, r *http.Request) {
	ip := clientNet(r)
	if !s.agents.allow(r.Context(), ip) {
		oauthError(w, http.StatusTooManyRequests, "invalid_request")
		return
	}
	refused := func(code string) {
		s.agents.fail(r.Context(), ip)
		oauthError(w, http.StatusBadRequest, code)
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		refused("invalid_request")
		return
	}
	f := r.PostForm
	in := accounts.AgentTokenRequest{ClientID: f.Get("client_id"), Resource: f.Get("resource")}
	switch f.Get("grant_type") {
	case "authorization_code":
		in.Code, in.RedirectURI, in.Verifier = f.Get("code"), f.Get("redirect_uri"), f.Get("code_verifier")
	case "refresh_token":
		if in.RefreshToken = f.Get("refresh_token"); in.RefreshToken == "" {
			refused("invalid_request")
			return
		}
	default:
		refused("unsupported_grant_type")
		return
	}
	t, err := s.svc.AgentToken(r.Context(), in)
	if errors.Is(err, accounts.ErrAgentGrant) {
		refused("invalid_grant")
		return
	}
	s.agents.pass(r.Context(), ip)
	if err != nil {
		s.log.Error("agent token", "err", err)
		oauthError(w, http.StatusInternalServerError, "server_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": t.Access, "token_type": "Bearer",
		"expires_in": int(accounts.AgentTokenTTL.Seconds()), "refresh_token": t.Refresh, "scope": strings.Join(t.Scopes, " ")})
}

func oauthError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

type agentKey struct{}

type agentIn[U any] struct {
	user  U
	agent accounts.Agent
}

// serveAgent serves MCP to an agent's access token; without a good one, it says where to get one.
func (s *Server[U]) serveAgent(w http.ResponseWriter, r *http.Request) {
	scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		token = ""
	}
	u, a, err := s.svc.AuthenticateAgent(r.Context(), token)
	if errors.Is(err, accounts.ErrSignedOut) {
		issuer, scopes := s.svc.AgentIssuer()
		challenge := fmt.Sprintf("Bearer resource_metadata=%q, scope=%q", issuer+protectedResourcePath+accounts.MCPPath, strings.Join(scopes, " "))
		if token != "" {
			challenge += `, error="invalid_token"`
		}
		w.Header().Set("WWW-Authenticate", challenge)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.o.Agents.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), agentKey{}, agentIn[U]{u, a})))
}

// AgentUser is whose agent calls, and the agent, on the context of a request to Options.Agents.
func AgentUser[U any](ctx context.Context) (u U, a accounts.Agent, ok bool) {
	in, ok := ctx.Value(agentKey{}).(agentIn[U])
	return in.user, in.agent, ok
}

// consenting reads the body and runs f, which fetches the client's description: each counts, so an account can't have
// the server fetch without bound.
func (s *Server[U]) consenting(w http.ResponseWriter, r *http.Request, body any, f func() (any, error)) {
	if !s.decode(w, r, body) {
		return
	}
	ip := clientNet(r)
	if !s.consents.allow(r.Context(), ip) {
		s.fail(w, r, ErrTooMany)
		return
	}
	s.consents.fail(r.Context(), ip)
	v, err := f()
	s.reply(w, r, http.StatusOK, v, err)
}

func (s *Server[U]) agentConsent(w http.ResponseWriter, r *http.Request) {
	var b accounts.AgentRequest
	s.consenting(w, r, &b, func() (any, error) { return s.svc.AgentConsent(r.Context(), b) })
}

func (s *Server[U]) answerAgent(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Request accounts.AgentRequest `json:"request"`
		// Scopes are those granted, none to refuse.
		Scopes []string `json:"scopes"`
	}
	s.consenting(w, r, &b, func() (any, error) {
		to, err := s.svc.AnswerAgent(r.Context(), s.current(r).user, b.Request, b.Scopes)
		return map[string]string{"redirect": to}, err
	})
}

func (s *Server[U]) listAgents(w http.ResponseWriter, r *http.Request) {
	list, err := s.svc.Agents(r.Context(), s.current(r).user)
	s.reply(w, r, http.StatusOK, list, err)
}

func (s *Server[U]) disconnectAgent(w http.ResponseWriter, r *http.Request) {
	s.noContent(w, r, s.svc.DisconnectAgent(r.Context(), s.current(r).user, r.PathValue("id")))
}

const (
	agentDocumentTimeout = 5 * time.Second
	maxAgentDocument     = 64 << 10
)

var errPrivateAddress = errors.New("not a public address")

// AgentDocument is the accounts.Options.AgentDocument of the app at appURL: it fetches over the public internet alone,
// the address checked as it is dialed (a name can resolve to anything), with no redirect, proxy or cookie. An app
// itself on this machine (development, tests) reaches it too.
func AgentDocument(appURL string) func(ctx context.Context, url string) ([]byte, error) {
	local := false
	if u, err := url.Parse(appURL); err == nil {
		ip, err := netip.ParseAddr(u.Hostname())
		local = u.Hostname() == "localhost" || err == nil && ip.IsLoopback()
	}
	dialer := &net.Dialer{Timeout: agentDocumentTimeout, Control: func(_, address string, _ syscall.RawConn) error {
		a, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if ip := a.Addr().Unmap(); public(ip) || local && ip.IsLoopback() {
			return nil
		}
		return errPrivateAddress
	}}
	c := &http.Client{Timeout: agentDocumentTimeout, Transport: &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, url string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		res, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("status %d", res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, maxAgentDocument+1))
		if err == nil && len(b) > maxAgentDocument {
			err = errors.New("too long")
		}
		return b, err
	}
}

// special are the ranges netip has no name for that aren't the public internet: this network, carrier NAT, protocol
// assignments, benchmarks, reserved; and those that embed an IPv4 address, which may be a private one.
var special = []netip.Prefix{netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32")}

func public(ip netip.Addr) bool {
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	return ip.IsGlobalUnicast() && !ip.IsPrivate()
}
