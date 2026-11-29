package domain

import (
	"errors"
	"fmt"

	"github.com/kipit-labs/kipitid/social"
)

// Kinds of failure; the API answers each with its own HTTP status. The ones social has are social's, so the
// friendships store and the social rules need no mapping.
var (
	ErrNotFound     = social.ErrNotFound
	ErrConflict     = social.ErrConflict
	ErrUnauthorized = social.ErrUnauthorized
	ErrForbidden    = errors.New("forbidden")
	ErrInvalid      = social.ErrInvalid
	ErrLimited      = errors.New("too many attempts")
	// ErrGone is something that was there and no longer is: an app's sync cursor past what kipitid keeps.
	ErrGone = errors.New("gone")
)

// Error is a failure the user can act on. Code names it for the web app,
// which shows the message in the user's language (errors.<code> in
// web/app/src/locales), filled in with Params.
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

// Codes lists every Error code, for the test that each has a translation.
var Codes []string

// Coded declares a user-facing error of kind with its code.
func Coded(kind error, code, msg string) *Error {
	Codes = append(Codes, code)
	return &Error{Kind: kind, Code: code, Msg: msg}
}
