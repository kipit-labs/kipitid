package provider

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Connecting a kipit app from the app itself (/connect), as GitHub's app manifests do: the app sends its admin's
// browser here with its URL, a kipitid admin approves, and the app's server trades the code it gets back, with its
// PKCE verifier, for a client of its own. Everything the client is comes from the app's URL, the same paths in every
// kipit app; nothing exists until the exchange, so an approval left there leaves nothing behind.

const (
	// ConnectTTL is how long the app has to exchange its code.
	ConnectTTL = time.Minute
	// MaxPendingConnects caps the approvals waiting for their exchange, which only admins make.
	MaxPendingConnects = 100
	// maxFreeID is how far PreviewConnect looks for a free client ID: kind, kind-2… kind-20.
	maxFreeID = 20
)

// The paths every kipit app serves, under its URL.
const (
	connectCallback = "/api/kipitid/connected"
	appRedirect     = "/api/auth/oidc/callback"
	appPoke         = "/api/kipitid/poke"
)

var (
	ErrAppURL         = domain.Coded(domain.ErrInvalid, "invalid_app_url", "an app's URL is https://<host> (http on localhost only), without a path, query or fragment")
	ErrConnectRequest = domain.Coded(domain.ErrInvalid, "invalid_connect_request", "the app's request lacks a valid state, code challenge (S256) or kind")
	ErrConnectCode    = domain.Coded(domain.ErrInvalid, "connect_code_invalid", "the code is unknown, used or expired, or the verifier is wrong")
	ErrConnectBusy    = domain.Coded(domain.ErrInvalid, "connect_busy", "too many approvals wait for their app: try again in a minute")
)

// ConnectRequest is what the app sends the browser with, and, once the admin chose it, its client ID.
type ConnectRequest struct {
	AppURL        string `json:"appUrl"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	State         string `json:"state"`
	CodeChallenge string `json:"codeChallenge"`
	ClientID      string `json:"clientId"`
}

// ConnectPreview is what the approval page shows: who asks, and the client it would get.
type ConnectPreview struct {
	Host                   string   `json:"host"`
	Name                   string   `json:"name"`
	ClientID               string   `json:"clientId"`
	RedirectURIs           []string `json:"redirectURIs"`
	PostLogoutRedirectURIs []string `json:"postLogoutRedirectURIs"`
	Poke                   string   `json:"poke"`
}

// pendingConnect is an approval waiting for its exchange.
type pendingConnect struct {
	client    domain.OIDCClient
	challenge string
	admin     string
	host      string
	expires   time.Time
}

// PreviewConnect checks the app's request and finds it a free client ID: its kind, else kind-2 and on.
func (s *Service) PreviewConnect(ctx context.Context, me domain.User, req ConnectRequest) (ConnectPreview, error) {
	if !me.IsAdmin() {
		return ConnectPreview{}, domain.ErrNotAdmin
	}
	c, _, err := connectClient(req)
	if err != nil {
		return ConnectPreview{}, err
	}
	for n := 1; n <= maxFreeID; n++ {
		id := req.Kind
		if n > 1 {
			id = fmt.Sprintf("%s-%d", req.Kind, n)
		}
		if free, err := s.freeID(ctx, id); err != nil {
			return ConnectPreview{}, err
		} else if free {
			c.ID = id
			break
		}
	}
	return ConnectPreview{Host: hostOf(c), Name: c.DisplayName(), ClientID: c.ID, RedirectURIs: c.RedirectURIs,
		PostLogoutRedirectURIs: c.PostLogoutRedirectURIs, Poke: c.Poke}, nil
}

// ApproveConnect answers the app's request: where the admin's browser goes back to, at the app, with a code that
// works once, for ConnectTTL, with the app's verifier; denied, with access_denied. issuer is kipitid's, which the app
// checks (RFC 9207).
func (s *Service) ApproveConnect(ctx context.Context, me domain.User, req ConnectRequest, deny bool, issuer string) (string, error) {
	if !me.IsAdmin() {
		return "", domain.ErrNotAdmin
	}
	c, appURL, err := connectClient(req)
	if err != nil {
		return "", err
	}
	back := url.Values{"state": {req.State}, "iss": {issuer}}
	if deny {
		back.Set("error", "access_denied")
		return appURL + connectCallback + "?" + back.Encode(), nil
	}
	c.ID = req.ClientID
	if err := CheckClient(c); err != nil {
		return "", err
	}
	if free, err := s.freeID(ctx, c.ID); err != nil {
		return "", err
	} else if !free {
		return "", ErrClientTaken
	}
	code := newSecret()
	now := s.now()
	s.mu.Lock()
	for k, p := range s.connects {
		if !now.Before(p.expires) {
			delete(s.connects, k)
		}
	}
	if len(s.connects) >= MaxPendingConnects {
		s.mu.Unlock()
		return "", ErrConnectBusy
	}
	s.connects[hashSecret(code)] = pendingConnect{client: c, challenge: req.CodeChallenge, admin: me.Email, host: hostOf(c),
		expires: now.Add(ConnectTTL)}
	s.mu.Unlock()
	back.Set("code", code)
	return appURL + connectCallback + "?" + back.Encode(), nil
}

// ExchangeConnect trades an approval's code and the app's PKCE verifier for its new client, made now, and its
// secret, shown this once. A code is spent by its first try, right or wrong.
func (s *Service) ExchangeConnect(ctx context.Context, code, verifier string) (string, string, error) {
	key := hashSecret(code)
	s.mu.Lock()
	p, ok := s.connects[key]
	delete(s.connects, key)
	s.mu.Unlock()
	if !ok || !s.now().Before(p.expires) {
		return "", "", ErrConnectCode
	}
	sum := sha256.Sum256([]byte(verifier))
	if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(p.challenge)) != 1 {
		s.record(ctx, domain.AuditEvent{Kind: domain.AuditConnectRefused, Detail: p.client.ID + ": wrong verifier, from " + p.host})
		return "", "", ErrConnectCode
	}
	c, secret := p.client, newSecret()
	c.SecretHashes, c.CreatedAt = []string{hashSecret(secret)}, s.now()
	if _, env := s.clients[c.ID]; env {
		return "", "", ErrClientTaken
	}
	if err := s.repos.CreateClient(ctx, c); domain.IsKind(err, domain.ErrConflict) {
		return "", "", ErrClientTaken
	} else if err != nil {
		return "", "", err
	}
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditClientCreated, Actor: p.admin, Detail: c.ID + ": connected from " + p.host})
	s.reloadWorld(ctx)
	return c.ID, secret, nil
}

// connectClient is the client the app's request describes, but its ID, and the app's URL as an origin.
func connectClient(req ConnectRequest) (domain.OIDCClient, string, error) {
	appURL, err := appOrigin(req.AppURL)
	if err != nil {
		return domain.OIDCClient{}, "", err
	}
	if !clientName.MatchString(req.Kind) || req.State == "" || len(req.State) > maxParam || !pkceChallenge.MatchString(req.CodeChallenge) {
		return domain.OIDCClient{}, "", ErrConnectRequest
	}
	name := strings.TrimSpace(req.Name)
	if utf8.RuneCountInString(name) > MaxClientName {
		return domain.OIDCClient{}, "", ErrClientNameLong
	}
	return domain.OIDCClient{Name: name, Profile: "kipit", RedirectURIs: []string{appURL + appRedirect},
		PostLogoutRedirectURIs: []string{appURL + "/"}, Poke: appURL + appPoke}, appURL, nil
}

// appOrigin is raw as scheme://host[:port]: https, or http on this machine, with no user, path, query or fragment.
func appOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", ErrAppURL
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLocal(u.Hostname())) {
		return "", ErrAppURL
	}
	return u.Scheme + "://" + u.Host, nil
}

// hostOf is the host the app's codes go to, as the approval page and the audit log name it.
func hostOf(c domain.OIDCClient) string {
	u, _ := url.Parse(c.RedirectURIs[0])
	return u.Host
}

// freeID is whether no app has id, in KIPITID_CLIENTS or the panel.
func (s *Service) freeID(ctx context.Context, id string) (bool, error) {
	if _, env := s.clients[id]; env {
		return false, nil
	}
	_, err := s.repos.GetClient(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return true, nil
	}
	return false, err
}
