package domain

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
)

// OIDCClient is an app that signs people in through kipitid, from KIPITID_CLIENTS.
type OIDCClient struct {
	// ID is the client_id, also the prefix of the app's groups ("<id>:admin").
	ID string `json:"id"`
	// Secrets holds the client secret, or two during a rotation: either is accepted.
	Secrets []string `json:"secrets"`
	// RedirectURIs are the only places a code is sent to, matched exactly.
	RedirectURIs []string `json:"redirectURIs"`
	// PostLogoutRedirectURIs are where signing out may send the browser back to.
	PostLogoutRedirectURIs []string `json:"postLogoutRedirectURIs"`
	// Profile is the kind of app: "kipit", a first-party kipit app (the kipit scope, /api/v1, pokes), or "oidc", any
	// app, sign-in only. Missing is kipit until 1.0 (provider.ProfileOf).
	Profile string `json:"profile,omitempty"`
	// Poke is where kipitid tells the app that people changed: kipit apps only.
	Poke string `json:"poke,omitempty"`
	// Name is what the consent screen and the account page call the app; ID when empty.
	Name string `json:"name,omitempty"`
	// URL is the page the app opens on, for people's list of apps; its first post-logout web page when empty.
	URL string `json:"url,omitempty"`
	// SkipConsent records an oidc app's grant at sign-in without asking: still listed and revocable.
	SkipConsent bool `json:"skipConsent,omitempty"`
	// Groups are the names the app's groups take: "editor" lets an admin put people in "<id>:editor".
	Groups []string `json:"groups,omitempty"`
	// Restricted lets only admins and members of one of the app's groups, or of AllowedGroups, sign in to it.
	Restricted bool `json:"restricted,omitempty"`
	// AllowedGroups are the shared groups a restricted app lets in; they do nothing on another.
	AllowedGroups []string `json:"allowedGroups,omitempty"`
	// MFA gives the app codes only from a session that passed a second factor, for apps that don't check amr.
	MFA bool `json:"mfa,omitempty"`
	// Public is an oidc app that can't keep a secret (on a phone, in a browser): it has none, PKCE is its proof, and
	// its redirect URIs may be its own scheme (RFC 8252); a loopback one matches on any port.
	Public bool `json:"public,omitempty"`

	// SecretHashes are the SHA-256 (hex) of the secrets of a client made in the admin panel, which keeps no secret
	// itself; either is accepted. Never in KIPITID_CLIENTS.
	SecretHashes []string `json:"-"`
	// Provisioned is a client made through the provision API (KIPITID_PROVISION_SECRET), which may delete it.
	Provisioned bool `json:"-"`
	// CreatedAt is when an admin made the client in the panel; zero for one in KIPITID_CLIENTS.
	CreatedAt time.Time `json:"-"`
}

// ClientRepository keeps the clients admins make in the admin panel; those in KIPITID_CLIENTS aren't in it.
type ClientRepository interface {
	// ListClients returns them by id.
	ListClients(ctx context.Context) ([]OIDCClient, error)
	// GetClient is ErrNotFound for an id that isn't one.
	GetClient(ctx context.Context, id string) (OIDCClient, error)
	// CreateClient is ErrConflict for an id taken. It starts with no calls, whatever an app of its id had.
	CreateClient(ctx context.Context, c OIDCClient) error
	// UpdateClient replaces everything but the id and creation time; ErrNotFound when gone.
	UpdateClient(ctx context.Context, c OIDCClient) error
	// DeleteClient deletes the client with its grants, pending sign-in requests, refresh tokens, theme switch and calls; ErrNotFound when
	// gone.
	DeleteClient(ctx context.Context, id string) error
	// ListThemed returns the ids of the apps that wear this server's theme, wherever they are set.
	ListThemed(ctx context.Context) ([]string, error)
	// SetThemed adds the app to them, or takes it out; setting it twice is no error.
	SetThemed(ctx context.Context, id string, on bool) error
	// ListAppCalls returns which app may call which, by caller then callee, wherever the apps are set.
	ListAppCalls(ctx context.Context) ([]AppCall, error)
	// SetAppCall makes or replaces what c's caller may do at its callee; DeleteAppCall ends it, if there was any.
	SetAppCall(ctx context.Context, c AppCall) error
	DeleteAppCall(ctx context.Context, caller, callee string) error
	// ListClientLogos returns the hash of each app's logo, by the app's id, wherever the app is set.
	ListClientLogos(ctx context.Context) (map[string]string, error)
	// GetClientLogo is the app's logo (PNG) and its hash, ErrNotFound without one.
	GetClientLogo(ctx context.Context, id string) ([]byte, string, error)
	// SetClientLogo replaces the app's logo; an empty one removes it.
	SetClientLogo(ctx context.Context, id string, png []byte, hash string) error
}

// Group is the app's group called name.
func (c OIDCClient) Group(name string) string { return c.ID + ":" + name }

// Allows is whether someone in groups may sign in to the app: anyone unless it is restricted.
func (c OIDCClient) Allows(groups []string) bool {
	return !c.Restricted || slices.ContainsFunc(groups, func(g string) bool {
		name, own := strings.CutPrefix(g, c.ID+":")
		return g == GroupAdmin || own && slices.Contains(c.Groups, name) || slices.Contains(c.AllowedGroups, g)
	})
}

// DisplayName is what people see the app called.
func (c OIDCClient) DisplayName() string { return cmp.Or(c.Name, c.ID) }

// Grant is what a person let an app know of them: the scopes it may ask for without asking them again, and when.
type Grant struct {
	UserID   string
	ClientID string
	Scopes   []string
	At       time.Time
}

// GrantRepository keeps the grants, one per person and app.
type GrantRepository interface {
	// GetGrant is ErrNotFound when the person granted the app nothing.
	GetGrant(ctx context.Context, userID, clientID string) (Grant, error)
	// SaveGrant makes or replaces the grant of g's person and app.
	SaveGrant(ctx context.Context, g Grant) error
	// ListGrants returns the person's grants, newest first.
	ListGrants(ctx context.Context, userID string) ([]Grant, error)
	// DeleteGrant deletes the grant with the app's refresh tokens for the person; ErrNotFound when there was none.
	DeleteGrant(ctx context.Context, userID, clientID string) error
}

// ErrFirstPartyOnly refuses /api/v1 to an app that isn't a kipit app, even with its right secret.
var ErrFirstPartyOnly = Coded(ErrForbidden, "first_party_only", "only kipit apps may call this API: this app signs people in, nothing more")

// AuthRequest is an app asking to sign someone in, from /oidc/authorize until its code is exchanged.
type AuthRequest struct {
	ID          string
	ClientID    string
	RedirectURI string
	State       string
	Nonce       string
	Scopes      []string
	// CodeChallenge is the PKCE S256 challenge, required.
	CodeChallenge string
	// BrowserHash is the SHA-256 of the random value in a cookie of the browser that made the request: only that
	// browser completes it.
	BrowserHash string
	// PromptNone is prompt=none: the app wants no kipitid page shown, only a code or login_required.
	PromptNone bool
	// PromptConsent is prompt=consent: the consent screen shows even when the person already granted the scopes.
	PromptConsent bool
	// MaxAge is how long ago the user may have signed in (max_age; 0 for prompt=login), nil for any time.
	MaxAge *time.Duration
	// UserID is who signed in, "" until then; AuthTime when, AMR how (RFC 8176 values).
	UserID   string
	AuthTime time.Time
	AMR      []string
	// SessionID is the session that signed in, the ID token's sid: an app ends what signed in from it when it ends.
	SessionID string
	// CodeHash is the SHA-256 of the code handed to the app, issued at CodeAt.
	CodeHash  string
	CodeAt    time.Time
	CreatedAt time.Time
}

// AuthRequestRepository keeps the sign-in requests of apps.
// SignedInRecently reports whether a sign-in at signedIn is recent enough for r: made for this very request, or
// within its max_age.
func (r AuthRequest) SignedInRecently(signedIn, now time.Time) bool {
	return r.MaxAge == nil || !signedIn.Before(r.CreatedAt) || now.Sub(signedIn) <= *r.MaxAge
}

type AuthRequestRepository interface {
	CreateAuthRequest(ctx context.Context, r AuthRequest) error
	GetAuthRequest(ctx context.Context, id string) (AuthRequest, error)
	// CompleteAuthRequest records who signed in, once: ErrNotFound for an unknown or already completed request.
	CompleteAuthRequest(ctx context.Context, id, userID, sessionID string, at time.Time, amr []string) error
	// SaveAuthCode sets the code of a completed request, once: ErrNotFound otherwise.
	SaveAuthCode(ctx context.Context, id, codeHash string, at time.Time) error
	// ConsumeAuthCode deletes and returns the request of the code, so a code works once.
	ConsumeAuthCode(ctx context.Context, codeHash string) (AuthRequest, error)
	DeleteAuthRequest(ctx context.Context, id string) error
	CountAuthRequests(ctx context.Context) (int, error)
	// DeleteAuthRequestsBefore deletes the requests created before t.
	DeleteAuthRequestsBefore(ctx context.Context, t time.Time) error
}

// SigningKey signs the tokens kipitid issues. The private key is sealed (Encryption) as stored.
type SigningKey struct {
	ID        string
	Algorithm string
	// PublicKey is PKIX DER; PrivateKey is PKCS #8 DER, sealed.
	PublicKey  []byte
	PrivateKey []byte
	CreatedAt  time.Time
}

// SigningKeyRepository keeps the token signing keys.
type SigningKeyRepository interface {
	CreateSigningKey(ctx context.Context, k SigningKey) error
	// ListSigningKeys returns every key, newest first.
	ListSigningKeys(ctx context.Context) ([]SigningKey, error)
}

// Encryption seals secrets kipitid stores, with the key of KIPITID_SECRET_KEY.
type Encryption interface {
	Seal(plain []byte) ([]byte, error)
	Open(sealed []byte) ([]byte, error)
}
