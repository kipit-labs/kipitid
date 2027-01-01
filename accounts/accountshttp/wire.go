package accountshttp

// The error JSON and its codes, and nothing else: the UI (@kipit-labs/accounts) generates its TypeScript types from
// this file alone, beside the accounts module's wire.go.

// Body is the error JSON WriteError writes: the message, the code the app translates, and what fills it in.
type Body struct {
	Error  string         `json:"error"`
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

// Codes of this package's errors, and those WriteError answers a bare kind with.
const (
	CodeCrossOrigin     = "cross_origin"
	CodeTooManyAttempts = "too_many_attempts"
	CodeNoPass          = "no_pass"
	CodeInvalidBody     = "invalid_body"
	CodeInvalid         = "invalid"
	CodeNotFound        = "not_found"
	CodeConflict        = "conflict"
	CodeInternal        = "internal"
)
