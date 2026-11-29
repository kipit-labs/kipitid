package domain

import (
	"context"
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
