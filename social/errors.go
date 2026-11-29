package social

import (
	"errors"
	"fmt"
)

// Kinds of failure. Adapters return (or wrap) ErrNotFound and ErrConflict;
// apps answer each kind with their own HTTP status.
var (
	ErrNotFound     = errors.New("not found")
	ErrConflict     = errors.New("conflict")
	ErrInvalid      = errors.New("invalid input")
	ErrUnauthorized = errors.New("unauthorized")
)

// MaxComment bounds a comment, in characters.
const MaxComment = 1000

// Error is a failure the user can act on. Code names it for the UI, which
// shows the message in the user's language, filled in with Params; Field is
// the input at fault. Apps map it to their own error type with errors.As.
type Error struct {
	Kind   error
	Code   string
	Field  string
	Msg    string
	Params map[string]any
}

func (e *Error) Error() string { return fmt.Sprintf("%v: %s", e.Kind, e.Msg) }
func (e *Error) Unwrap() error { return e.Kind }

var (
	ErrSelfFriend     = &Error{Kind: ErrInvalid, Code: "self_friend", Field: "user", Msg: "you can't befriend yourself"}
	ErrCommentEmpty   = &Error{Kind: ErrInvalid, Code: "comment_empty", Field: "body", Msg: "write a comment first"}
	ErrCommentTooLong = &Error{Kind: ErrInvalid, Code: "comment_too_long", Field: "body",
		Msg: fmt.Sprintf("a comment is at most %d characters", MaxComment), Params: map[string]any{"max": MaxComment}}
	// ErrBody is a request body socialhttp could not read.
	ErrBody = &Error{Kind: ErrInvalid, Code: "invalid_body", Msg: "invalid JSON body"}
)

// Codes lists every Error code, for the apps' tests that each has a
// translation.
var Codes = []string{ErrSelfFriend.Code, ErrCommentEmpty.Code, ErrCommentTooLong.Code, ErrBody.Code}
