package accounts

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"time"
)

// Connecting the app to its kipitid from its admin pages, with no environment variable: an admin past the admin pages'
// second factor names kipitid, approves the app there, and the code kipitid sends the browser back with becomes the
// app's client ID and secret, stored sealed (Options.Connection, Options.Secrets). The protocol is the app's
// (Options.Connector, the client module's); the app takes the connection at its next start (StoredHome), or at once if
// it wires itself again (Options.OnConnected).

// ConnectTTL is how long an admin has to approve the app at kipitid.
const ConnectTTL = 10 * time.Minute

var (
	ErrConnectOff         = Coded(ErrInvalid, CodeConnectOff, "connecting to kipitid from the admin pages is off: the app needs a secret key to seal its client secret")
	ErrConnectEnv         = Coded(ErrForbidden, CodeConnectEnv, "the app's environment sets its kipitid: change it there")
	ErrInvalidIssuer      = Coded(ErrInvalid, CodeInvalidIssuer, "kipitid's address is a host name or an https URL, without a path")
	ErrNotKipitid         = Coded(ErrInvalid, CodeNotKipitid, "this address isn't a kipitid that connects apps")
	ErrKipitidUnavailable = Coded(ErrInvalid, CodeKipitidUnavailable, "kipitid can't be reached: try again")
	ErrConnectExpired     = Coded(ErrUnauthorized, CodeConnectExpired, "this connection is unknown, used or expired: start again from the admin pages")
	ErrConnectDenied      = Coded(ErrForbidden, CodeConnectDenied, "kipitid's admin didn't connect the app")
	ErrDisconnectSynced   = Coded(ErrForbidden, CodeDisconnectSynced, "kipitid's people are in the app: it runs connected to kipitid only")
)

// Connection is the app's client at its kipitid, made from its admin pages.
type Connection struct {
	Issuer   string
	ClientID string
	// Secret is the client secret, sealed with Options.Secrets.
	Secret []byte
	At     time.Time
}

// ConnectionRepo keeps the app's one Connection.
type ConnectionRepo interface {
	// Connection is ErrNotFound when the app wasn't connected from its pages.
	Connection(ctx context.Context) (Connection, error)
	SaveConnection(ctx context.Context, c Connection) error
	// DeleteConnection is nil when there is none.
	DeleteConnection(ctx context.Context) error
}

// ConnectRequest is what the app asks kipitid for: its URL, name and kind (the client ID it suggests), and the
// flow's state and PKCE challenge (S256).
type ConnectRequest struct {
	AppURL, Name, Kind, State, Challenge string
}

// Connector is the protocol at kipitid, in the app (the client module's). Failures wrap ErrNotKipitid when issuer
// isn't a kipitid that connects apps; any other is kipitid unavailable.
type Connector interface {
	// Start is where to send the admin's browser to approve the app at issuer.
	Start(ctx context.Context, issuer string, r ConnectRequest) (string, error)
	// Exchange trades the code kipitid sent the browser back with, and the flow's PKCE verifier, for the app's client.
	Exchange(ctx context.Context, issuer, code, verifier string) (clientID, secret string, err error)
}

// connectFlow is a connection between its two requests, by its state's hash: the admin's session that started it
// finishes it.
type connectFlow struct {
	issuer, verifier, userID, sessionHash, page string
}

// connectOn is whether the app can be connected from its pages.
func (s *Service[U]) connectOn() bool {
	return s.opts.Connection != nil && s.opts.Connector != nil && s.opts.Secrets != nil
}

// KipitidLink is the app's connection to its kipitid, for an admin.
func (s *Service[U]) KipitidLink(ctx context.Context, me U) (KipitidLink, error) {
	if !s.acct(&me).IsAdmin() {
		return KipitidLink{}, ErrNotAdmin
	}
	link := KipitidLink{Synced: s.opts.Kipitid != nil}
	var c Connection
	err := ErrNotFound
	if s.opts.Connection != nil {
		c, err = s.opts.Connection.Connection(ctx)
	}
	switch {
	case err == nil:
		at := c.At
		link.Issuer, link.ClientID, link.At = c.Issuer, c.ClientID, &at
		link.Pending = s.opts.Home == nil || s.opts.Home.Issuer != c.Issuer
	case !errors.Is(err, ErrNotFound):
		return KipitidLink{}, err
	case s.opts.Home != nil:
		link.Issuer, link.Env = s.opts.Home.Issuer, true
	}
	return link, nil
}

// StartConnect starts connecting the app to the kipitid at issuer (a host name or an https URL): where to send the
// admin's browser to approve it there. page is the app's page the browser comes back to.
func (s *Service[U]) StartConnect(ctx context.Context, me U, sess Session, issuer, page string) (string, error) {
	if err := s.AdminAccess(me, sess); err != nil {
		return "", err
	}
	if !s.connectOn() {
		return "", ErrConnectOff
	}
	if err := s.notFromEnv(ctx); err != nil {
		return "", err
	}
	issuer, err := issuerOf(issuer)
	if err != nil {
		return "", err
	}
	state, verifier := randomToken(24), randomToken(48)
	sum := sha256.Sum256([]byte(verifier))
	to, err := s.opts.Connector.Start(ctx, issuer, ConnectRequest{AppURL: s.opts.AppURL, Name: s.opts.Name, Kind: s.opts.Name, State: state,
		Challenge: base64.RawURLEncoding.EncodeToString(sum[:])})
	if errors.Is(err, ErrNotKipitid) {
		return "", ErrNotKipitid
	} else if err != nil {
		s.log.Warn("kipitid", "issuer", issuer, "err", err)
		return "", ErrKipitidUnavailable
	}
	s.connects.put(HashToken(state), connectFlow{issuer: issuer, verifier: verifier, userID: s.acct(&me).ID, sessionHash: sess.TokenHash,
		page: localPath(page)},
		s.now().Add(ConnectTTL))
	return to, nil
}

// FinishConnect ends the connection kipitid sent the admin's browser back with (response, its query): the app's
// client is stored, and Options.OnConnected told. Only the admin session that started it may finish it. page is the
// one StartConnect was given, "/" for a flow unknown.
func (s *Service[U]) FinishConnect(ctx context.Context, me U, sess Session, response url.Values) (page string, err error) {
	if err := s.AdminAccess(me, sess); err != nil {
		return "/", err
	}
	f, _, ok := s.connects.take(HashToken(response.Get("state")))
	if !ok || response.Get("state") == "" {
		return "/", ErrConnectExpired
	}
	return f.page, s.finishConnect(ctx, me, sess, f, response)
}

func (s *Service[U]) finishConnect(ctx context.Context, me U, sess Session, f connectFlow, response url.Values) error {
	if f.sessionHash != sess.TokenHash || f.userID != s.acct(&me).ID {
		return ErrConnectExpired
	}
	if response.Get("iss") != f.issuer { // RFC 9207: the answer comes from the kipitid the flow went to
		return ErrConnectExpired
	}
	if response.Get("error") != "" {
		return ErrConnectDenied
	}
	clientID, secret, err := s.opts.Connector.Exchange(ctx, f.issuer, response.Get("code"), f.verifier)
	if err != nil {
		s.log.Warn("kipitid: exchange the connect code", "issuer", f.issuer, "err", err)
		return ErrKipitidUnavailable
	}
	sealed, err := s.opts.Secrets.Seal([]byte(secret))
	if err != nil {
		return err
	}
	c := Connection{Issuer: f.issuer, ClientID: clientID, Secret: sealed, At: s.now()}
	if err := s.opts.Connection.SaveConnection(ctx, c); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditKipitidConnected, Actor: s.acct(&me).Email, Detail: f.issuer + " as " + clientID})
	if s.opts.OnConnected != nil {
		s.opts.OnConnected(c)
	}
	return nil
}

// Disconnect removes the connection made on the admin pages; the app runs without it from its next start. Refused
// once kipitid's people are in the app, and for a connection the environment sets.
func (s *Service[U]) Disconnect(ctx context.Context, me U, sess Session) error {
	if err := s.AdminAccess(me, sess); err != nil {
		return err
	}
	if s.opts.Connection == nil {
		return ErrConnectOff
	}
	if err := s.notFromEnv(ctx); err != nil {
		return err
	}
	if s.opts.Kipitid != nil {
		return ErrDisconnectSynced
	}
	c, err := s.opts.Connection.Connection(ctx)
	if errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	if err := s.opts.Connection.DeleteConnection(ctx); err != nil {
		return err
	}
	s.Record(ctx, AuditEvent{Kind: AuditKipitidDisconnected, Actor: s.acct(&me).Email, Detail: c.Issuer})
	return nil
}

// notFromEnv refuses to change a home provider the environment set: one running with no connection stored.
func (s *Service[U]) notFromEnv(ctx context.Context) error {
	if s.opts.Home == nil {
		return nil
	}
	_, err := s.opts.Connection.Connection(ctx)
	if errors.Is(err, ErrNotFound) {
		return ErrConnectEnv
	}
	return err
}

// StoredHome is the connection made on the admin pages, its secret opened, for the app to sign in with at start when
// its environment sets no provider; ok is false when there is none.
func StoredHome(ctx context.Context, repo ConnectionRepo, secrets Secrets) (issuer, clientID, secret string, ok bool, err error) {
	c, err := repo.Connection(ctx)
	if errors.Is(err, ErrNotFound) {
		return "", "", "", false, nil
	} else if err != nil {
		return "", "", "", false, err
	}
	if secrets == nil {
		return "", "", "", false, errors.New("accounts: a kipitid connection is stored, but no secret key opens its client secret")
	}
	plain, err := secrets.Open(c.Secret)
	if err != nil {
		return "", "", "", false, err
	}
	return c.Issuer, c.ClientID, string(plain), true, nil
}

// issuerOf is kipitid's address as an issuer: https://<host>[:port], or http on this machine. A bare host name is
// https.
func issuerOf(raw string) (string, error) {
	raw = strings.TrimSuffix(strings.TrimSpace(raw), "/")
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrInvalidIssuer
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !localHost(u.Hostname())) {
		return "", ErrInvalidIssuer
	}
	return u.Scheme + "://" + u.Host, nil
}

func localHost(h string) bool { return h == "localhost" || h == "127.0.0.1" || h == "::1" }
