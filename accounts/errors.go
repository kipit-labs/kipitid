package accounts

import (
	"errors"
	"fmt"
)

// Kinds of failure. Adapters return (or wrap) ErrNotFound and ErrConflict; apps answer each kind with their own HTTP
// status.
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalid      = errors.New("invalid input")
	ErrUnauthorized = errors.New("unauthorized")
	ErrForbidden    = errors.New("forbidden")
	ErrLimited      = errors.New("too many attempts")
)

// Error is a failure the user can act on. Code names it for the UI, which shows the message in the user's language,
// filled in with Params.
type Error struct {
	Kind   error
	Code   string
	Msg    string
	Params map[string]any
}

func (e *Error) Error() string { return fmt.Sprintf("%v: %s", e.Kind, e.Msg) }
func (e *Error) Unwrap() error { return e.Kind }

// Is matches an Error of the same code, so a copy with its own Params is still the declared error.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

// Codes lists every Error code, for the apps' tests that each has a translation.
var Codes []string

// Coded declares a user-facing error of kind with its code.
func Coded(kind error, code, msg string) *Error {
	Codes = append(Codes, code)
	return &Error{Kind: kind, Code: code, Msg: msg}
}

const (
	// MinPassword is the shortest password, in characters.
	MinPassword = 10
	// MaxPasswordBytes is the longest: bcrypt ignores the rest, so refuse rather than truncate.
	MaxPasswordBytes = 72
	// MaxName is the longest name, in characters.
	MaxName        = 80
	maxBanReason   = 500
	maxPasskeyName = 60
)

var (
	ErrSignedOut          = Coded(ErrUnauthorized, "signed_out", "sign in first")
	ErrWrongCredentials   = Coded(ErrUnauthorized, "invalid_credentials", "wrong email or password")
	ErrLocked             = Coded(ErrLimited, "account_locked", "too many wrong passwords: try again later or reset it")
	ErrBanned             = Coded(ErrForbidden, "banned", "this account is banned")
	ErrWrongSetupToken    = Coded(ErrUnauthorized, "wrong_setup_token", "wrong setup token: it is in the server logs")
	ErrSetupDone          = Coded(ErrInvalid, "setup_done", "setup already completed")
	ErrNotAdmin           = Coded(ErrForbidden, "admin_only", "only admins can do this")
	ErrInvalidEmail       = Coded(ErrInvalid, "invalid_email", "enter a valid email address")
	ErrEmailTaken         = Coded(ErrConflict, "email_taken", "an account already uses this email")
	ErrRegistrationClosed = Coded(ErrForbidden, "registration_closed", "sign-up is by invite only")
	ErrInvalidInvite      = Coded(ErrInvalid, "invalid_invite", "this invite link is invalid, used or expired")
	ErrInvalidSignUp      = Coded(ErrInvalid, "invalid_signup", "this link is invalid, used or expired: sign up again")
	ErrInvalidReset       = Coded(ErrInvalid, "invalid_reset", "this link is invalid, used or expired: ask for a new one")
	ErrEmailDisabled      = Coded(ErrInvalid, "email_disabled", "this server sends no email: ask an admin for a link")
	ErrWrongPassword      = Coded(ErrInvalid, "wrong_password", "wrong password")
	ErrCurrentSession     = Coded(ErrInvalid, "current_session", "this is your current session: sign out instead")
	ErrLastAdmin          = Coded(ErrConflict, "last_admin", "make someone else admin first: the others need one")
	ErrNameTooLong        = Coded(ErrInvalid, "name_too_long", fmt.Sprintf("name must be at most %d characters", MaxName))
	errPasswordShort      = Coded(ErrInvalid, "password_too_short", fmt.Sprintf("password must be at least %d characters", MinPassword))
	errPasswordLong       = Coded(ErrInvalid, "password_too_long", fmt.Sprintf("password must be at most %d bytes", MaxPasswordBytes))
	// ErrBannedUser refuses an admin action on a banned account.
	ErrBannedUser     = Coded(ErrConflict, "banned_user", "lift their ban first")
	ErrSelf           = Coded(ErrInvalid, "self", "not on your own account")
	ErrAdminUser      = Coded(ErrConflict, "admin_user", "remove them from admins first")
	ErrReasonRequired = Coded(ErrInvalid, "reason_required", "tell them why")
	ErrReasonTooLong  = Coded(ErrInvalid, "reason_too_long", fmt.Sprintf("the reason is at most %d characters", maxBanReason))
	// ErrUsernameTaken refuses a username another account has, or had: adapters return it.
	ErrUsernameTaken    = Coded(ErrConflict, "username_taken", "this username is taken")
	ErrUsernamesOff     = Coded(ErrForbidden, "usernames_off", "this app has no usernames")
	ErrUnknownGroup     = Coded(ErrInvalid, "unknown_group", "no such group")
	ErrInvalidUsername  = Coded(ErrInvalid, "invalid_username", fmt.Sprintf("a username is %d to %d letters, digits, dots, dashes or underscores, starting and ending with a letter or digit", minUsernameLength, maxUsernameLength))
	ErrUsernameReserved = Coded(ErrInvalid, "username_reserved", "this username is reserved")
	ErrInvalidFilter    = Coded(ErrInvalid, "invalid_filter", "this filter is not valid")
	// ErrPasswordsOff refuses a password on a passkey-only instance (Options.PasswordsOff).
	ErrPasswordsOff = Coded(ErrForbidden, "passwords_off", "passwords are off here: use a passkey")
	// ErrConfirmRequired is a change to how an account without a password signs in, before it confirmed it's them.
	ErrConfirmRequired = Coded(ErrForbidden, "confirm_required", "confirm it's you: sign in again at one of your providers")
)

// Second factors and passkeys.
var (
	ErrMFASetupRequired = Coded(ErrForbidden, "mfa_setup_required", "admins need a second factor: add an authenticator app or a passkey first")
	ErrStepUpRequired   = Coded(ErrForbidden, "step_up_required", "confirm it's you with your second factor first")
	ErrWrongCode        = Coded(ErrInvalid, "wrong_code", "wrong code")
	ErrCodeUsed         = Coded(ErrInvalid, "code_used", "this code was already used: wait for the next one")
	ErrMFALocked        = Coded(ErrLimited, "mfa_locked", "too many wrong codes: try again later")
	ErrTOTPOn           = Coded(ErrConflict, "totp_on", "the authenticator app is already set up")
	ErrTOTPOff          = Coded(ErrConflict, "totp_off", "no authenticator app is set up")
	ErrTOTPSetupExpired = Coded(ErrInvalid, "totp_setup_expired", "the setup expired: start again")
	ErrTOTPNeedsKey     = Coded(ErrInvalid, "totp_needs_key", "authenticator apps need a secret key on the server")
	// ErrSignInExpired is a second step that waited too long, or whose browser never had a first.
	ErrSignInExpired = Coded(ErrUnauthorized, "sign_in_expired", "the sign-in expired: enter your password again")
	// ErrNoSecondFactor is a right password on an account none of whose second factors works here now: its passkeys
	// alone, and passkeys off.
	ErrNoSecondFactor = Coded(ErrForbidden, "mfa_unavailable", "none of your second factors works on this server now: ask your admin")
	ErrPasskeysOff    = Coded(ErrInvalid, "passkeys_off", "passkeys need the app at a domain name")
	ErrPasskeyRefused = Coded(ErrInvalid, "passkey_refused", "the passkey didn't work or took too long: try again")
	ErrPasskeyExists  = Coded(ErrConflict, "passkey_exists", "this passkey is already registered")
	ErrNoPasskey      = Coded(ErrInvalid, "no_passkey", "this account has no passkey")
	ErrPasskeyName    = Coded(ErrInvalid, "passkey_name", fmt.Sprintf("name the passkey, in at most %d characters", maxPasskeyName))
	// ErrRecoveryNeedsAdmin is a reset link to an account whose second factor can't be passed without its passkeys:
	// no authenticator app here, no recovery code left.
	ErrRecoveryNeedsAdmin = Coded(ErrForbidden, "recovery_needs_admin", "your second factor can't be passed without your passkey: ask your admin")
	// ErrRecoveryNeedsEmail is a recovery link asked of a server sending no email: the admin never holds one.
	ErrRecoveryNeedsEmail = Coded(ErrInvalid, "recovery_needs_email", "this server sends no email: ask its hoster for a recovery link")
)

// ErrPasskeyCloned is a passkey that signed with a counter no higher than the last: another device holds its key.
var ErrPasskeyCloned = errors.New("the passkey's signature counter went back: it may be copied")

func init() {
	ErrNameTooLong.Params = map[string]any{"max": MaxName}
	errPasswordShort.Params = map[string]any{"min": MinPassword}
	errPasswordLong.Params = map[string]any{"max": MaxPasswordBytes}
	ErrReasonTooLong.Params = map[string]any{"max": maxBanReason}
	ErrInvalidUsername.Params = map[string]any{"min": minUsernameLength, "max": maxUsernameLength}
	ErrPasskeyName.Params = map[string]any{"max": maxPasskeyName}
}

// Banned is ErrBanned with the reason the account sees.
func Banned(reason string) error {
	e := *ErrBanned
	e.Params = map[string]any{"reason": reason}
	return &e
}

// The errors naming the app or its settings, in its words (Options Name, KeyName, RecoveryCommand). They stay the
// declared errors: Is matches by code.

func reworded(e *Error, msg string) *Error {
	c := *e
	c.Msg = msg
	return &c
}

func (s *Service[U]) errTOTPNeedsKey() error {
	if s.opts.KeyName == "" {
		return ErrTOTPNeedsKey
	}
	return reworded(ErrTOTPNeedsKey, "authenticator apps need "+s.opts.KeyName+" on the server")
}

func (s *Service[U]) errPasskeysOff() error {
	return reworded(ErrPasskeysOff, "passkeys need "+s.opts.Name+" at a domain name")
}

func (s *Service[U]) errRecoveryNeedsEmail() error {
	if s.opts.RecoveryCommand == "" {
		return ErrRecoveryNeedsEmail
	}
	return reworded(ErrRecoveryNeedsEmail, "this server sends no email: run "+s.opts.RecoveryCommand+" <email> on the server")
}
