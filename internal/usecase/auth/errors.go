package auth

import (
	"github.com/kipit-labs/kipitid/accounts"
	"github.com/kipit-labs/kipitid/internal/domain"
)

// The accounts module's errors kipitid's own code and handlers name.
var (
	ErrSignedOut          = accounts.ErrSignedOut
	ErrWrongCredentials   = accounts.ErrWrongCredentials
	ErrLocked             = accounts.ErrLocked
	ErrBanned             = accounts.ErrBanned
	ErrWrongSetupToken    = accounts.ErrWrongSetupToken
	ErrSetupDone          = accounts.ErrSetupDone
	ErrNotAdmin           = accounts.ErrNotAdmin
	ErrInvalidEmail       = accounts.ErrInvalidEmail
	ErrEmailTaken         = accounts.ErrEmailTaken
	ErrRegistrationClosed = accounts.ErrRegistrationClosed
	ErrInvalidInvite      = accounts.ErrInvalidInvite
	ErrInvalidSignUp      = accounts.ErrInvalidSignUp
	ErrInvalidReset       = accounts.ErrInvalidReset
	ErrEmailDisabled      = accounts.ErrEmailDisabled
	ErrWrongPassword      = accounts.ErrWrongPassword
	ErrCurrentSession     = accounts.ErrCurrentSession
	ErrLastAdmin          = accounts.ErrLastAdmin
	ErrNameTooLong        = accounts.ErrNameTooLong
	ErrBannedUser         = accounts.ErrBannedUser
	ErrSelf               = accounts.ErrSelf
	ErrAdminUser          = accounts.ErrAdminUser
	ErrReasonRequired     = accounts.ErrReasonRequired
	ErrReasonTooLong      = accounts.ErrReasonTooLong
	ErrInvalidUsername    = accounts.ErrInvalidUsername
	ErrConfirmRequired    = accounts.ErrConfirmRequired
	ErrStepUpRequired     = accounts.ErrStepUpRequired
	ErrWrongCode          = accounts.ErrWrongCode
	ErrCodeUsed           = accounts.ErrCodeUsed
	ErrPasskeyRefused     = accounts.ErrPasskeyRefused
)

// kipitid's own errors.
var (
	ErrInvalidLanguage   = domain.Coded(domain.ErrInvalid, "invalid_language", "language must be en or fr")
	ErrInvalidUnit       = domain.Coded(domain.ErrInvalid, "invalid_unit", "unit must be kg or lb")
	ErrInvalidVisibility = domain.Coded(domain.ErrInvalid, "invalid_visibility", "visibility must be private, friends or public")
	ErrUnknownGroup      = domain.Coded(domain.ErrInvalid, "unknown_group", "no such group")
)

// The accounts module's types, durations and helpers kipitid's handlers name.
type (
	SessionView   = accounts.SessionView
	InviteLink    = accounts.InviteLink
	PasskeyAnswer = accounts.PasskeyAnswer
	Ceremony      = accounts.Ceremony
	NewPasskey    = accounts.NewPasskey
	RecoveryStart = accounts.RecoveryStart
	Proof         = accounts.Proof
	SecondStep    = accounts.SecondStep
	MFAState      = accounts.MFAState
	TOTPSetup     = accounts.TOTPSetup
	AuditQuery    = accounts.AuditQuery
)

const (
	SessionTTL     = accounts.SessionTTL
	IdleTTL        = accounts.IdleTTL
	InviteTTL      = accounts.InviteTTL
	ResetTTL       = accounts.ResetTTL
	AdminResetTTL  = accounts.AdminResetTTL
	DeviceTTL      = accounts.DeviceTTL
	SignUpTTL      = accounts.SignUpTTL
	SecondStepTTL  = accounts.SecondStepTTL
	AdminMFAWindow = accounts.AdminMFAWindow
	ConfirmWindow  = accounts.ConfirmWindow
	AuditPage      = accounts.AuditPage
)

var (
	TOTPCode = accounts.TOTPCode
	Username = accounts.Username
)
