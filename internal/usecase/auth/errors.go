package auth

import (
	"fmt"

	"github.com/kipit-labs/kipitid/internal/domain"
)

var (
	ErrSignedOut          = domain.Coded(domain.ErrUnauthorized, "signed_out", "sign in first")
	ErrWrongCredentials   = domain.Coded(domain.ErrUnauthorized, "invalid_credentials", "wrong email or password")
	ErrLocked             = domain.Coded(domain.ErrLimited, "account_locked", "too many wrong passwords: try again later or reset it")
	ErrBanned             = domain.Coded(domain.ErrForbidden, "banned", "this account is banned")
	ErrWrongSetupToken    = domain.Coded(domain.ErrUnauthorized, "wrong_setup_token", "wrong setup token: it is in the server logs")
	ErrSetupDone          = domain.Coded(domain.ErrInvalid, "setup_done", "setup already completed")
	ErrNotAdmin           = domain.Coded(domain.ErrForbidden, "admin_only", "only admins can do this")
	ErrInvalidEmail       = domain.Coded(domain.ErrInvalid, "invalid_email", "enter a valid email address")
	ErrEmailTaken         = domain.Coded(domain.ErrConflict, "email_taken", "an account already uses this email")
	ErrRegistrationClosed = domain.Coded(domain.ErrForbidden, "registration_closed", "sign-up is by invite only")
	ErrInvalidInvite      = domain.Coded(domain.ErrInvalid, "invalid_invite", "this invite link is invalid, used or expired")
	ErrInvalidSignUp      = domain.Coded(domain.ErrInvalid, "invalid_signup", "this link is invalid, used or expired: sign up again")
	ErrInvalidReset       = domain.Coded(domain.ErrInvalid, "invalid_reset", "this link is invalid, used or expired: ask for a new one")
	ErrEmailDisabled      = domain.Coded(domain.ErrInvalid, "email_disabled", "this server sends no email: ask an admin for a link")
	ErrInvalidLanguage    = domain.Coded(domain.ErrInvalid, "invalid_language", "language must be en or fr")
	ErrInvalidUnit        = domain.Coded(domain.ErrInvalid, "invalid_unit", "unit must be kg or lb")
	ErrInvalidVisibility  = domain.Coded(domain.ErrInvalid, "invalid_visibility", "visibility must be private, friends or public")
	ErrWrongPassword      = domain.Coded(domain.ErrInvalid, "wrong_password", "wrong password")
	ErrCurrentSession     = domain.Coded(domain.ErrInvalid, "current_session", "this is your current session: sign out instead")
	ErrLastAdmin          = domain.Coded(domain.ErrConflict, "last_admin", "make someone else admin first: the others need one")
	ErrNameTooLong        = domain.Coded(domain.ErrInvalid, "name_too_long", fmt.Sprintf("name must be at most %d characters", maxNameLength))
	errPasswordShort      = domain.Coded(domain.ErrInvalid, "password_too_short", fmt.Sprintf("password must be at least %d characters", minPasswordLength))
	errPasswordLong       = domain.Coded(domain.ErrInvalid, "password_too_long", fmt.Sprintf("password must be at most %d bytes", maxPasswordBytes))
)

func init() {
	ErrNameTooLong.Params = map[string]any{"max": maxNameLength}
	errPasswordShort.Params = map[string]any{"min": minPasswordLength}
	errPasswordLong.Params = map[string]any{"max": maxPasswordBytes}
}

// banned is ErrBanned with the reason the user sees.
func banned(reason string) error {
	e := *ErrBanned
	e.Params = map[string]any{"reason": reason}
	return &e
}

// ErrBannedUser refuses an admin action on a banned account.
var ErrBannedUser = domain.Coded(domain.ErrConflict, "banned_user", "lift their ban first")
