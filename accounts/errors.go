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

var (
	ErrSignedOut          = Coded(ErrUnauthorized, CodeSignedOut, "sign in first")
	ErrWrongCredentials   = Coded(ErrUnauthorized, CodeInvalidCredentials, "wrong email or password")
	ErrLocked             = Coded(ErrLimited, CodeAccountLocked, "too many wrong passwords: try again later or reset it")
	ErrBanned             = Coded(ErrForbidden, CodeBanned, "this account is banned")
	ErrWrongSetupToken    = Coded(ErrUnauthorized, CodeWrongSetupToken, "wrong setup token: it is in the server logs")
	ErrSetupDone          = Coded(ErrInvalid, CodeSetupDone, "setup already completed")
	ErrNotAdmin           = Coded(ErrForbidden, CodeAdminOnly, "only admins can do this")
	ErrInvalidEmail       = Coded(ErrInvalid, CodeInvalidEmail, "enter a valid email address")
	ErrEmailTaken         = Coded(ErrConflict, CodeEmailTaken, "an account already uses this email")
	ErrRegistrationClosed = Coded(ErrForbidden, CodeRegistrationClosed, "sign-up is by invite only")
	ErrInvalidInvite      = Coded(ErrInvalid, CodeInvalidInvite, "this invite link is invalid, used or expired")
	ErrInvalidSignUp      = Coded(ErrInvalid, CodeInvalidSignup, "this link is invalid, used or expired: sign up again")
	ErrInvalidReset       = Coded(ErrInvalid, CodeInvalidReset, "this link is invalid, used or expired: ask for a new one")
	// ErrInvalidEmailChange is the link of a change of address used, replaced, expired, or another account's.
	ErrInvalidEmailChange = Coded(ErrInvalid, CodeInvalidEmailChange, "this link is invalid, used or expired, or for another account: ask for the change again")
	// ErrEmailRequired is a link used for an account with no email: the person gives one with it.
	ErrEmailRequired  = Coded(ErrInvalid, CodeEmailRequired, "give the email you will sign in with")
	ErrEmailDisabled  = Coded(ErrInvalid, CodeEmailDisabled, "this server sends no email: ask an admin for a link")
	ErrWrongPassword  = Coded(ErrInvalid, CodeWrongPassword, "wrong password")
	ErrCurrentSession = Coded(ErrInvalid, CodeCurrentSession, "this is your current session: sign out instead")
	ErrLastAdmin      = Coded(ErrConflict, CodeLastAdmin, "make someone else admin first: the others need one")
	ErrNameTooLong    = Coded(ErrInvalid, CodeNameTooLong, fmt.Sprintf("name must be at most %d characters", MaxName))
	errPasswordShort  = Coded(ErrInvalid, CodePasswordTooShort, fmt.Sprintf("password must be at least %d characters", MinPassword))
	errPasswordLong   = Coded(ErrInvalid, CodePasswordTooLong, fmt.Sprintf("password must be at most %d bytes", MaxPasswordBytes))
	// ErrBannedUser refuses an admin action on a banned account.
	ErrBannedUser     = Coded(ErrConflict, CodeBannedUser, "lift their ban first")
	ErrSelf           = Coded(ErrInvalid, CodeSelf, "not on your own account")
	ErrAdminUser      = Coded(ErrConflict, CodeAdminUser, "remove them from admins first")
	ErrReasonRequired = Coded(ErrInvalid, CodeReasonRequired, "tell them why")
	ErrReasonTooLong  = Coded(ErrInvalid, CodeReasonTooLong, fmt.Sprintf("the reason is at most %d characters", MaxBanReason))
	// ErrUsernameTaken refuses a username another account has, or had: adapters return it.
	ErrUsernameTaken    = Coded(ErrConflict, CodeUsernameTaken, "this username is taken")
	ErrUsernamesOff     = Coded(ErrForbidden, CodeUsernamesOff, "this app has no usernames")
	ErrUnknownGroup     = Coded(ErrInvalid, CodeUnknownGroup, "no such group")
	ErrInvalidUsername  = Coded(ErrInvalid, CodeInvalidUsername, fmt.Sprintf("a username is %d to %d letters, digits, dots, dashes or underscores, starting and ending with a letter or digit", minUsernameLength, maxUsernameLength))
	ErrUsernameReserved = Coded(ErrInvalid, CodeUsernameReserved, "this username is reserved")
	ErrInvalidFilter    = Coded(ErrInvalid, CodeInvalidFilter, "this filter is not valid")
	// ErrPasswordsOff refuses a password on a passkey-only instance (Options.PasswordsOff).
	ErrPasswordsOff = Coded(ErrForbidden, CodePasswordsOff, "passwords are off here: use a passkey")
	// ErrConfirmRequired is a change to how an account without a password signs in, before it confirmed it's them.
	ErrConfirmRequired = Coded(ErrForbidden, CodeConfirmRequired, "confirm it's you: sign in again at one of your providers")
)

// Second factors and passkeys.
var (
	ErrMFASetupRequired = Coded(ErrForbidden, CodeMfaSetupRequired, "admins need a second factor: add an authenticator app or a passkey first")
	ErrStepUpRequired   = Coded(ErrForbidden, CodeStepUpRequired, "confirm it's you with your second factor first")
	ErrWrongCode        = Coded(ErrInvalid, CodeWrongCode, "wrong code")
	ErrCodeUsed         = Coded(ErrInvalid, CodeCodeUsed, "this code was already used: wait for the next one")
	ErrMFALocked        = Coded(ErrLimited, CodeMfaLocked, "too many wrong codes: try again later")
	ErrTOTPOn           = Coded(ErrConflict, CodeTotpOn, "the authenticator app is already set up")
	ErrTOTPOff          = Coded(ErrConflict, CodeTotpOff, "no authenticator app is set up")
	ErrTOTPSetupExpired = Coded(ErrInvalid, CodeTotpSetupExpired, "the setup expired: start again")
	ErrTOTPNeedsKey     = Coded(ErrInvalid, CodeTotpNeedsKey, "authenticator apps need a secret key on the server")
	// ErrSignInExpired is a second step that waited too long, or whose browser never had a first.
	ErrSignInExpired = Coded(ErrUnauthorized, CodeSignInExpired, "the sign-in expired: enter your password again")
	// ErrNoSecondFactor is a right password on an account none of whose second factors works here now: its passkeys
	// alone, and passkeys off.
	ErrNoSecondFactor = Coded(ErrForbidden, CodeMfaUnavailable, "none of your second factors works on this server now: ask your admin")
	ErrPasskeysOff    = Coded(ErrInvalid, CodePasskeysOff, "passkeys need the app at a domain name")
	ErrPasskeyRefused = Coded(ErrInvalid, CodePasskeyRefused, "the passkey didn't work or took too long: try again")
	ErrPasskeyExists  = Coded(ErrConflict, CodePasskeyExists, "this passkey is already registered")
	ErrNoPasskey      = Coded(ErrInvalid, CodeNoPasskey, "this account has no passkey")
	ErrPasskeyName    = Coded(ErrInvalid, CodePasskeyName, fmt.Sprintf("name the passkey, in at most %d characters", MaxPasskeyName))
	// ErrRecoveryNeedsAdmin is a reset link to an account whose second factor can't be passed without its passkeys:
	// no authenticator app here, no recovery code left.
	ErrRecoveryNeedsAdmin = Coded(ErrForbidden, CodeRecoveryNeedsAdmin, "your second factor can't be passed without your passkey: ask your admin")
	// ErrRecoveryNeedsEmail is a recovery link asked of a server sending no email: the admin never holds one.
	ErrRecoveryNeedsEmail = Coded(ErrInvalid, CodeRecoveryNeedsEmail, "this server sends no email: ask its hoster for a recovery link")
)

// ErrPasskeyCloned is a passkey that signed with a counter no higher than the last: another device holds its key.
var ErrPasskeyCloned = errors.New("the passkey's signature counter went back: it may be copied")

func init() {
	ErrNameTooLong.Params = map[string]any{"max": MaxName}
	errPasswordShort.Params = map[string]any{"min": MinPassword}
	errPasswordLong.Params = map[string]any{"max": MaxPasswordBytes}
	ErrReasonTooLong.Params = map[string]any{"max": MaxBanReason}
	ErrInvalidUsername.Params = map[string]any{"min": minUsernameLength, "max": maxUsernameLength}
	ErrPasskeyName.Params = map[string]any{"max": MaxPasskeyName}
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
