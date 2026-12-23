package domain

import (
	"context"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/social"
)

type Unit string

const (
	UnitKg Unit = "kg"
	UnitLb Unit = "lb"
)

// GroupAdmin is admin of kipitid and of every app. An app's own groups are "<client>:<name>", for the names its
// client declares (OIDCClient.Groups).
const GroupAdmin = accounts.GroupAdmin

// ErrNotAdmin refuses an admin action to a member.
var ErrNotAdmin = accounts.ErrNotAdmin

// ErrUsernameTaken refuses a username another account has, or had.
var ErrUsernameTaken = accounts.ErrUsernameTaken

// Groups are the groups an admin may put people in without any app: the apps' groups come on top
// (provider.Groups).
var Groups = []string{GroupAdmin}

// User is a kipitid account: the accounts module's Account, and what the kipit apps share of a person.
type User struct {
	accounts.Account
	Unit       Unit              `json:"unit"`
	Visibility social.Visibility `json:"visibility"`
	// Picture is the name of their picture in the bucket, new with each picture: the apps have it as its version. ""
	// without one.
	Picture string `json:"picture,omitempty"`
	// PictureToken is what the picture's public address has, for the apps that aren't kipit's.
	PictureToken string `json:"-"`
	// SessionsRevokedAt is the last sign-out the apps copy: they sign out what was signed in before it.
	SessionsRevokedAt *time.Time `json:"-"`
}

// Account reaches the module's part of u (accounts.Options.Account).
func Account(u *User) *accounts.Account { return &u.Account }

// The accounts module's records, kept by the store.
type (
	Session       = accounts.Session
	Invite        = accounts.Invite
	SignUp        = accounts.SignUp
	PasswordReset = accounts.PasswordReset
)

// SignInKinds are the audit events where an account signs in.
var SignInKinds = accounts.SignInKinds

// The storage the accounts module runs on, kipitid's own beside it.
type (
	SignUpRepository  = accounts.LinkRepo
	ResetRepository   = accounts.LinkRepo
	SessionRepository = accounts.SessionRepo
	PasswordHasher    = accounts.Hasher
	Mailer            = accounts.Mailer
)

// UserRepository keeps accounts.
type UserRepository interface {
	accounts.UserRepo[User]
	// UpdateProfile saves u's name, language, unit and visibility.
	UpdateProfile(ctx context.Context, u User) error
}

// InviteRepository keeps the links to join.
type InviteRepository interface {
	accounts.InviteRepo[User]
}
