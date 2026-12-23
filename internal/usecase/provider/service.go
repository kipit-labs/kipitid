// Package provider holds the rules of kipitid as an OpenID Connect provider: which apps may ask, their sign-in
// requests and codes, what a token says about a person, and the keys signing it. The protocol itself is
// zitadel's op, in internal/delivery/oidc.
package provider

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/kipit-labs/kipitid/internal/domain"
)

// Repos is the storage the provider runs on.
type Repos interface {
	GetUser(ctx context.Context, id string) (domain.User, error)
	// GetSessionByID returns session id while it is live: ErrNotFound once signed out, revoked or expired.
	GetSessionByID(ctx context.Context, id string) (domain.Session, error)
	domain.AuthRequestRepository
	domain.SigningKeyRepository
	domain.GrantRepository
	domain.ClientRepository
	domain.GroupRepository
	domain.RefreshTokenRepository
	Record(ctx context.Context, e domain.AuditEvent) error
}

const (
	// AuthRequestTTL is how long someone has to sign in once an app sent them.
	AuthRequestTTL = 30 * time.Minute
	// CodeTTL is how long the app has to exchange the code.
	CodeTTL = time.Minute
	// TokenTTL is how long ID and access tokens last.
	TokenTTL = 10 * time.Minute
	// RefreshIdle is how long a refresh token lasts unused; RefreshMaxAge how long its family lasts after the sign-in
	// it came from: then the person signs in again.
	RefreshIdle   = 7 * 24 * time.Hour
	RefreshMaxAge = 30 * 24 * time.Hour
	// KeyGrace is how long a replaced signing key stays published: past it, nothing it signed is still valid.
	KeyGrace = TokenTTL + time.Minute
	// maxDetail caps what a request brings into the audit log.
	maxDetail = 512
	// maxParam caps an app's state and nonce, which kipitid keeps until the code is exchanged.
	maxParam = 512
	// MaxPendingRequests caps the sign-in requests waiting at once (each a few KB at most), whoever makes them.
	MaxPendingRequests = 10_000
)

var (
	ErrUnknownClient = errors.New("unknown client")
	ErrWrongSecret   = errors.New("wrong client secret")
	ErrPKCERequired  = fmt.Errorf("%w: PKCE with code_challenge_method S256 is required", domain.ErrInvalid)
	ErrRequestGone   = fmt.Errorf("%w: this sign-in request is unknown, used or expired", domain.ErrNotFound)
	ErrCodeInvalid   = errors.New("the code is unknown, used or expired")
	ErrUserGone      = errors.New("the account is banned or deleted")
	ErrSessionEnded  = errors.New("the kipitid session that signed in has ended")
	errNoBrowser     = errors.New("a sign-in request needs its browser's value")
	ErrRequestTooBig = fmt.Errorf("%w: state and nonce take up to 512 bytes, code_challenge 43 to 128 base64url characters", domain.ErrInvalid)
	ErrBusy          = errors.New("too many sign-in requests waiting, try again later")
	ErrSignInAgain   = errors.New("the app asks for a more recent sign-in")
	ErrMFARequired   = errors.New("the app takes only sign-ins that passed a second factor")
)

// Service is kipitid's side of signing people in to apps.
type Service struct {
	repos   Repos
	crypt   domain.Encryption
	clients map[string]domain.OIDCClient
	// envWorld is a kipit app in KIPITID_CLIENTS; panelWorld one made in the panel (LoadWorld, kept by each change).
	envWorld   bool
	panelWorld atomic.Bool
	log        *slog.Logger
	now        func() time.Time

	mu              sync.Mutex
	keys            map[string]*rsa.PrivateKey // opened signing keys, by id
	provisionSecret string                     // KIPITID_PROVISION_SECRET: the provision API is off without it

	adminMFAOptional bool // KIPITID_ADMIN_MFA=false (Claims)
	// pictureURL starts the picture claim; "" while kipitid keeps no pictures.
	pictureURL string
}

// PicturesAt has oidc apps told where people's pictures are: at url and the picture's token.
func (s *Service) PicturesAt(url string) { s.pictureURL = url }

// AdminMFAOptional has the apps hear of an admin without a second factor (KIPITID_ADMIN_MFA=false).
func (s *Service) AdminMFAOptional() { s.adminMFAOptional = true }

// NewService serves clients (validated by config); crypt seals the signing keys.
func NewService(repos Repos, crypt domain.Encryption, clients []domain.OIDCClient, log *slog.Logger) *Service {
	s := &Service{repos: repos, crypt: crypt, clients: map[string]domain.OIDCClient{}, log: log, now: time.Now,
		keys: map[string]*rsa.PrivateKey{}, envWorld: World(clients)}
	for _, c := range clients {
		s.clients[c.ID] = c
	}
	return s
}

// Client is client id: one of KIPITID_CLIENTS, else one an admin made in the panel.
func (s *Service) Client(ctx context.Context, id string) (domain.OIDCClient, error) {
	if c, ok := s.clients[id]; ok {
		return c, nil
	}
	c, err := s.repos.GetClient(ctx, id)
	if domain.IsKind(err, domain.ErrNotFound) {
		return domain.OIDCClient{}, ErrUnknownClient
	}
	return c, err
}

// CheckSecret accepts either secret of the client.
func (s *Service) CheckSecret(ctx context.Context, id, secret string) error {
	c, err := s.Client(ctx, id)
	if err != nil {
		return err
	}
	if !secretOK(c, secret) {
		return ErrWrongSecret
	}
	return nil
}

// secretOK compares hashes, in constant time, so neither a secret's content nor its length shows in the timing. A
// panel client keeps only its secrets' hashes.
func secretOK(c domain.OIDCClient, secret string) bool {
	given := sha256.Sum256([]byte(secret))
	ok := 0
	for _, want := range c.Secrets {
		w := sha256.Sum256([]byte(want))
		ok |= subtle.ConstantTimeCompare(given[:], w[:])
	}
	for _, h := range c.SecretHashes {
		w, _ := hex.DecodeString(h)
		ok |= subtle.ConstantTimeCompare(given[:], w)
	}
	return ok == 1
}

// TokenRefused records a refused token request: reason is the OAuth error.
func (s *Service) TokenRefused(ctx context.Context, clientID, reason string) {
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditTokenRefused, Detail: clientID + ": " + reason})
}

// SignedOut records that u signed out of kipitid from the app clientID.
func (s *Service) SignedOut(ctx context.Context, u domain.User, clientID string) {
	s.record(ctx, domain.AuditEvent{Kind: domain.AuditAppSignedOut, Email: u.Email, Detail: clientID})
}

// record writes a security event with the requesting client, as auth's does; a failure is only logged.
func (s *Service) record(ctx context.Context, e domain.AuditEvent) {
	c := domain.ClientFrom(ctx)
	e.At, e.IP, e.Net, e.UserAgent = s.now(), truncate(c.IP, 64), truncate(domain.NetOf(c.IP), 64), truncate(c.UserAgent, maxDetail)
	e.Detail = truncate(e.Detail, maxDetail)
	if err := s.repos.Record(context.WithoutCancel(ctx), e); err != nil {
		s.log.Error("audit", "kind", e.Kind, "err", err)
	}
}

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
