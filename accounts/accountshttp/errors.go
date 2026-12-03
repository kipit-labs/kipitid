package accountshttp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/kipit-labs/kipitid/accounts"
)

// The errors this package answers with besides the module's; WriteError (the app's) renders them as any other.
var (
	ErrCrossOrigin = &accounts.Error{Kind: accounts.ErrForbidden, Code: "cross_origin", Msg: "cross-origin request refused"}
	ErrTooMany     = &accounts.Error{Kind: accounts.ErrLimited, Code: "too_many_attempts", Msg: "too many attempts, try again later"}
	ErrBody        = &accounts.Error{Kind: accounts.ErrInvalid, Code: "invalid_body", Msg: "the body must be JSON (Content-Type: application/json)"}
)

// Codes are the codes of this package's errors, and those WriteError answers a bare kind with: each needs a
// translation in the app, beside accounts.Codes.
var Codes = []string{ErrCrossOrigin.Code, ErrTooMany.Code, ErrBody.Code, "invalid", "not_found", "conflict", "internal"}

// Body is the error JSON WriteError writes: the message, the code the app translates, and what fills it in.
type Body struct {
	Error  string         `json:"error"`
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

// WriteError answers err with Body, its status by kind: 401 unauthorized, 403 forbidden, 404 not found, 409
// conflict, 429 limited, 400 for the others the user can act on; a request canceled gets 499 and nothing logged, any
// other error 500, logged to log (none when nil).
func WriteError(w http.ResponseWriter, err error, log *slog.Logger) {
	var ce *accounts.Error
	switch {
	case errors.As(err, &ce):
		writeJSON(w, status(ce.Kind), Body{ce.Msg, ce.Code, ce.Params})
	case errors.Is(err, accounts.ErrInvalid):
		writeJSON(w, http.StatusBadRequest, Body{err.Error(), "invalid", nil})
	case errors.Is(err, accounts.ErrNotFound):
		writeJSON(w, http.StatusNotFound, Body{"not found", "not_found", nil})
	case errors.Is(err, accounts.ErrConflict):
		writeJSON(w, http.StatusConflict, Body{"already exists", "conflict", nil})
	case errors.Is(err, context.Canceled):
		// The client went away (a reload, a closed tab): nobody reads the answer.
		w.WriteHeader(499)
	default:
		if log != nil {
			log.Error("request failed", "err", err)
		}
		writeJSON(w, http.StatusInternalServerError, Body{"internal error", "internal", nil})
	}
}

func status(kind error) int {
	switch {
	case errors.Is(kind, accounts.ErrUnauthorized):
		return http.StatusUnauthorized
	case errors.Is(kind, accounts.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(kind, accounts.ErrConflict):
		return http.StatusConflict
	case errors.Is(kind, accounts.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(kind, accounts.ErrLimited):
		return http.StatusTooManyRequests
	default:
		return http.StatusBadRequest
	}
}

func (s *Server[U]) fail(w http.ResponseWriter, r *http.Request, err error) {
	if s.o.WriteError != nil {
		s.o.WriteError(w, r, err)
		return
	}
	WriteError(w, err, s.log)
}

// readJSON reads a JSON body into v: ErrBody, with what is wrong, otherwise. Only application/json is read: a
// cross-site form can't send it.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		return ErrBody
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		e := *ErrBody
		e.Msg = "invalid JSON body: " + err.Error()
		return &e
	}
	return nil
}

// decode reads the body into v, or answers why it can't.
func (s *Server[U]) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := readJSON(w, r, v); err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server[U]) reply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, status, v)
}

func (s *Server[U]) noContent(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
