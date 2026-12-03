// Package accounts holds the rules of accounts: the first admin, sign-up by invite or open registration, password
// sign-in, sessions, password resets and changes, email verification, bans, admins, account deletion, passkeys, second
// factors (TOTP, recovery codes) and the security events they write. Storage stays in the app, behind Repo; hashing,
// mail, WebAuthn and sealing are ports it fills (Options). The app's user type embeds Account.
package accounts

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// GroupAdmin is the group of the admins. Apps with no other groups store it alone.
const GroupAdmin = "admin"

// Account is the part of an app's user the module reads and writes; the app's user type embeds it.
type Account struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	// EmailVerifiedAt is when the email was shown to reach its owner (an emailed invite or sign-up link); nil while
	// unverified.
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	Name            string     `json:"name"`
	// Username is the name the account picked to be known by, lower case, "" until then; its for good once taken
	// (UserRepo.SetUsername). Always "" without Options.Usernames.
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"-"`
	// Groups the account belongs to, sorted; GroupAdmin makes it an admin.
	Groups []string `json:"groups"`
	// Language is "en", "fr", or "" until picked: the emails are in it.
	Language string `json:"language"`
	// BannedAt is set while the account may not sign in; BanReason tells them why.
	BannedAt  *time.Time `json:"bannedAt,omitempty"`
	BanReason string     `json:"banReason,omitempty"`
	CreatedAt time.Time  `json:"createdAt"`
	// TOTPSecret is the authenticator app's key, sealed (Secrets, base64), "" while TOTP is off.
	TOTPSecret string `json:"-"`
	// MFA is whether the account has a second factor: TOTP or a passkey. Read only: the store fills it in from
	// TOTPSecret and the passkeys.
	MFA bool `json:"mfa"`
	// LastSignInAt is when the account last signed in (SignInKinds in the audit log), nil if never. Read only, set by
	// ListUsers alone.
	LastSignInAt *time.Time `json:"lastSignInAt,omitempty"`
	// LinkOwed is an account of the home provider's whose friendships kipitid hasn't taken yet (Kipitid.Linked): no
	// session of it starts with kipitid connected until it did.
	LinkOwed bool `json:"-"`
}

func (a Account) IsAdmin() bool { return slices.Contains(a.Groups, GroupAdmin) }

// SignInKinds are the audit events where an account signs in: a sign-in, and the setup, sign-up, invite or password
// reset that signs it in.
var SignInKinds = []AuditKind{AuditSignIn, AuditSetup, AuditRegistered, AuditInviteAccepted, AuditPasswordReset}

// Session is a signed-in browser. Only a hash of its token is stored; ID names it to its owner and grants nothing.
type Session struct {
	ID        string `json:"id"`
	TokenHash string `json:"-"`
	UserID    string `json:"-"`
	// UserAgent and IP are the client's: IP follows it as the session is used.
	UserAgent  string    `json:"userAgent"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
	ExpiresAt  time.Time `json:"expiresAt"`
	// AMR is how it signed in, as OpenID Connect's amr values (RFC 8176): "pwd", "otp", "hwk"/"swk" (a passkey),
	// "mfa" once a second factor passed. MFAAt is when one last did, at sign-in or since (a step-up); nil for none.
	AMR   []string   `json:"-"`
	MFAAt *time.Time `json:"-"`
	// ConfirmedAt is when its account, having no password, last proved it's them another way (the app's: a sign-in
	// again at a provider); it stands in for the password for ConfirmWindow.
	ConfirmedAt *time.Time `json:"-"`
	// IDToken and SID are the home provider's, for a session signed in there: signing out sends the ID token back,
	// and a sign-out of that SID there ends this session. Admin is whether the provider said admin at this sign-in:
	// such an account is admin only in the sessions that say so. Empty for any other session.
	IDToken string `json:"-"`
	SID     string `json:"-"`
	Admin   bool   `json:"-"`
}

type Invite struct {
	ID        string     `json:"id"`
	TokenHash string     `json:"-"`
	Email     string     `json:"email"`
	CreatedBy string     `json:"createdBy"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	UsedAt    *time.Time `json:"usedAt,omitempty"`
	// Emailed is whether the link went out by email: accepting it then verifies the email.
	Emailed bool `json:"emailed"`
}

// SignUp is a sign-up waiting for its email to be verified: the account is made from it when the link is opened.
type SignUp struct {
	TokenHash    string
	Email        string
	Name         string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
	ExpiresAt    time.Time
}

// PasswordReset is a link to choose a new password; an account has at most one.
type PasswordReset struct {
	TokenHash string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
	// Recovery is a link that removes the account's second factors, for whoever lost them all.
	Recovery bool
}

// Passkey is a WebAuthn credential: a key on a device or in a password manager that signs the person in.
type Passkey struct {
	ID     string `json:"id"`
	UserID string `json:"-"`
	Name   string `json:"name"`
	// CredentialID is the authenticator's name for the key (base64url); Credential the record the WebAuthn library
	// keeps about it (public key, counter, flags), opaque here.
	CredentialID string `json:"-"`
	Credential   []byte `json:"-"`
	// Synced is a key the device may back up or sync (a password manager's, a phone's), which counts as a software key
	// ("swk"); others stay on their hardware ("hwk").
	Synced     bool       `json:"synced"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// AMR is the amr value (RFC 8176) a sign-in with p adds.
func (p Passkey) AMR() string {
	if p.Synced {
		return "swk"
	}
	return "hwk"
}

// NetOf is the network failures from ip count against: an IPv4 address itself, or an IPv6 address's /64, which one
// subscriber usually holds whole and can pick any address in.
func NetOf(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	p, _ := a.Prefix(64)
	return p.String()
}

// Client is who makes a request, recorded on the sessions it starts and the events it causes.
type Client struct {
	UserAgent string
	IP        string
}

type clientKey struct{}

// WithClient attaches the requesting client to ctx: the app's HTTP layer does it for every request.
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, clientKey{}, c)
}

// ErrNoClient is a sign-in without WithClient on its context: the per-network lock would count every network's
// failures as one, and let anyone lock any account. A programmer error, answered as an internal one.
var ErrNoClient = errors.New("accounts: no client on the context: call WithClient with the request's IP")

// wayIn is why a local way in, or a check of its token, can't go on: local login off, or no client.
func (s *Service[U]) wayIn(ctx context.Context) error {
	return cmp.Or(s.localOff(), needClient(ctx))
}

// needClient is ErrNoClient without the request's client: every way in and every check of a token needs it.
func needClient(ctx context.Context) error {
	_, err := clientNet(ctx)
	return err
}

// clientNet is the network the request comes from (NetOf), or ErrNoClient.
func clientNet(ctx context.Context) (string, error) {
	c, ok := ctx.Value(clientKey{}).(Client)
	if !ok || c.IP == "" {
		return "", ErrNoClient
	}
	return NetOf(c.IP), nil
}

// ClientFrom returns the client attached by WithClient, or a zero Client.
func ClientFrom(ctx context.Context) Client {
	c, _ := ctx.Value(clientKey{}).(Client)
	return c
}
