package domain

import (
	"context"
	"slices"
	"time"

	"github.com/kipit-labs/kipitid/social"
)

type Unit string

const (
	UnitKg Unit = "kg"
	UnitLb Unit = "lb"
)

// GroupAdmin is admin of kipitid and of every app. An app's own groups are "<client>:<name>", for the names its
// client declares (OIDCClient.Groups).
const GroupAdmin = "admin"

// ErrNotAdmin refuses an admin action to a member.
var ErrNotAdmin = Coded(ErrForbidden, "admin_only", "only admins can do this")

// ErrUsernameTaken refuses a username another account has, or had.
var ErrUsernameTaken = Coded(ErrConflict, "username_taken", "this username is taken")

// Groups are the groups an admin may put people in without any app: the apps' groups come on top
// (provider.Groups).
var Groups = []string{GroupAdmin}

type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	// EmailVerifiedAt is when the email was shown to reach its owner (an emailed invite, a provider's verified
	// email); nil while unverified.
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	Name            string     `json:"name"`
	// Username is the name the account picked to be known by in the apps (preferred_username), "" until then: lower
	// case, its for good once taken (UserRepository.SetUsername).
	Username     string `json:"username,omitempty"`
	PasswordHash string `json:"-"`
	// Groups the user belongs to, sorted; "admin" makes them an admin.
	Groups []string `json:"groups"`
	// Language is "en", "fr", or "" until picked.
	Language   string            `json:"language"`
	Unit       Unit              `json:"unit"`
	Visibility social.Visibility `json:"visibility"`
	// BannedAt is set while the user may not sign in; BanReason tells them why.
	BannedAt  *time.Time `json:"bannedAt,omitempty"`
	BanReason string     `json:"banReason,omitempty"`
	// SessionsRevokedAt is the last sign-out the apps copy: they sign out what was signed in before it.
	SessionsRevokedAt *time.Time `json:"-"`
	CreatedAt         time.Time  `json:"createdAt"`
	// TOTPSecret is the authenticator app's key, sealed (Encryption, base64), "" while TOTP is off.
	TOTPSecret string `json:"-"`
	// MFA is whether the account has a second factor: TOTP or a passkey. Read only, from TOTPSecret and the passkeys.
	MFA bool `json:"mfa"`
	// LastSignInAt is when the account last signed in (SignInKinds in the audit log), nil if never. Read only, set by
	// ListUsers alone.
	LastSignInAt *time.Time `json:"lastSignInAt,omitempty"`
}

// SignInKinds are the audit events where an account signs in: a sign-in, and the setup, sign-up, invite or password
// reset that signs it in.
var SignInKinds = []AuditKind{AuditSignIn, AuditSetup, AuditRegistered, AuditInviteAccepted, AuditPasswordReset}

func (u User) IsAdmin() bool { return slices.Contains(u.Groups, GroupAdmin) }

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
	// ConfirmedAt is when its account, having no password, last signed in again at one of its providers in it.
	ConfirmedAt *time.Time `json:"-"`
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

// SignUpRepository keeps the sign-ups waiting for their link.
type SignUpRepository interface {
	// ReplaceSignUp keeps s as its email's only sign-up, and forgets the expired ones.
	ReplaceSignUp(ctx context.Context, s SignUp) error
	// ConsumeSignUp deletes and returns the unexpired sign-up of the token, so a link works once: ErrNotFound
	// otherwise.
	ConsumeSignUp(ctx context.Context, tokenHash string) (SignUp, error)
}

// PasswordReset is a link to choose a new password; a user has at most one.
type PasswordReset struct {
	TokenHash string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
	// Recovery is a link that removes the account's second factors, for whoever lost them all.
	Recovery bool
}

// UserRepository keeps accounts.
type UserRepository interface {
	CountUsers(ctx context.Context) (int, error)
	// CreateUser stores u with its groups; ErrConflict when the email is taken, ErrUsernameTaken when u.Username is.
	CreateUser(ctx context.Context, u User) (User, error)
	GetUser(ctx context.Context, id string) (User, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)
	// UpdateProfile saves u's name, language, unit and visibility.
	UpdateProfile(ctx context.Context, u User) error
	UpdatePassword(ctx context.Context, id, hash string) error
	// ListUsers returns every account, by name, with its LastSignInAt.
	ListUsers(ctx context.Context) ([]User, error)
	// SetUsername sets the user's username; ErrUsernameTaken when another account has or ever had it, so a name
	// never passes from one person to another.
	SetUsername(ctx context.Context, id, name string) error
	// SetGroup adds the user to group, or removes them.
	SetGroup(ctx context.Context, id, group string, member bool) error
	// SetBan bans the user (at set) or lifts the ban (nil).
	SetBan(ctx context.Context, id string, at *time.Time, reason string) error
	// DeleteUser removes the account with its groups, sessions, invites and reset links.
	DeleteUser(ctx context.Context, id string) error
}

// SessionRepository keeps signed-in browsers.
type SessionRepository interface {
	CreateSession(ctx context.Context, s Session) error
	// GetSession returns ErrNotFound for unknown or expired sessions.
	GetSession(ctx context.Context, tokenHash string) (Session, error)
	// TouchSession records that the session was used at from ip.
	TouchSession(ctx context.Context, tokenHash string, at time.Time, ip string) error
	// ListSessions returns the user's live sessions, most recently used first.
	ListSessions(ctx context.Context, userID string) ([]Session, error)
	// DeleteSession ends a session on purpose (a sign-out): the apps drop theirs signed in from it too
	// (user.sessions_revoked naming it), as DeleteSessionByID does; DeleteUserSessions has them drop all of the
	// user's.
	DeleteSession(ctx context.Context, tokenHash string) error
	// ExpireSession deletes a session that ran out (unused too long): no event, the apps' sessions live on.
	ExpireSession(ctx context.Context, tokenHash string) error
	// DeleteSessionByID deletes one of the user's sessions, or returns ErrNotFound.
	DeleteSessionByID(ctx context.Context, userID, id string) error
	// DeleteUserSessions deletes every session of the user but the one of keepTokenHash ("" for none), and has the
	// apps drop all of the user's even when none was left: theirs outlive a kipitid session running out.
	DeleteUserSessions(ctx context.Context, userID, keepTokenHash string) error
	DeleteExpiredSessions(ctx context.Context) error
	// SetSessionMFA records that the session passed a second factor at at, and how it is signed in now.
	SetSessionMFA(ctx context.Context, tokenHash string, amr []string, at time.Time) error
	// SetSessionConfirmed records that the session's account confirmed it's them at at, by a provider.
	SetSessionConfirmed(ctx context.Context, tokenHash string, at time.Time) error
}

// InviteRepository keeps the links to join.
type InviteRepository interface {
	CreateInvite(ctx context.Context, i Invite) (Invite, error)
	// ListInvites returns the unused, unexpired invites, newest first.
	ListInvites(ctx context.Context) ([]Invite, error)
	// GetInvite returns the invite of tokenHash while AcceptInvite would take it: unused, unexpired, its maker still
	// an unbanned admin; ErrNotFound otherwise.
	GetInvite(ctx context.Context, tokenHash string) (Invite, error)
	// OpenInvite notes that the invite's page showed its email; true only the first time.
	OpenInvite(ctx context.Context, id string) (bool, error)
	// AcceptInvite marks the invite used and creates u with its email, verified when the invite was emailed, in one
	// transaction, linking ext to it when set; ErrNotFound for unknown, used or expired invites, ErrConflict when the
	// email has an account or ext is linked.
	AcceptInvite(ctx context.Context, tokenHash string, u User, ext *ExternalIdentity) (User, error)
	// MarkInviteEmailed records that the invite's link went out by email.
	MarkInviteEmailed(ctx context.Context, id string) error
	// DeleteInvite deletes the invite and returns it.
	DeleteInvite(ctx context.Context, id string) (Invite, error)
}

// ResetRepository keeps password reset links.
type ResetRepository interface {
	// ReplaceReset stores r, dropping the user's earlier one.
	ReplaceReset(ctx context.Context, r PasswordReset) error
	GetReset(ctx context.Context, userID string) (PasswordReset, error)
	// FindReset returns the unexpired reset of tokenHash, leaving it to ConsumeReset.
	FindReset(ctx context.Context, tokenHash string) (PasswordReset, error)
	// ConsumeReset deletes and returns the unexpired reset, so a link works once.
	ConsumeReset(ctx context.Context, tokenHash string) (PasswordReset, error)
	DeleteResets(ctx context.Context, userID string) error
}

// PasswordHasher hashes passwords for storage and checks them.
type PasswordHasher interface {
	Hash(password string) (string, error)
	// Compare returns an error unless password is the one hash was made from.
	Compare(hash, password string) error
}

// Mailer sends a plain-text email.
type Mailer interface {
	Send(ctx context.Context, to, subject, body string) error
}
