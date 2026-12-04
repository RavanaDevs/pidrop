// Package apperr defines errors that carry a plain-language message for the
// person using PiDrop, a stable code for the app, and an HTTP status.
package apperr

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// Error is shown to the user as-is. Never put an HTTP status or Go error
// text in Message.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// New returns an Error.
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// As returns the *Error inside err, if any.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// Errors shared across packages.
var (
	Unauthorized = New(http.StatusUnauthorized, "not_paired", "This device isn't paired with PiDrop yet.")
	Forbidden    = New(http.StatusForbidden, "forbidden", "This device isn't allowed to do that.")
	NotFound     = New(http.StatusNotFound, "not_found", "That doesn't exist any more.")
)

// BadRequest returns a 400 error with a message.
func BadRequest(message string) *Error {
	return New(http.StatusBadRequest, "bad_request", message)
}

// Internal is shown when something unexpected fails on the server.
var Internal = New(http.StatusInternalServerError, "server_error",
	"Something went wrong on the PiDrop server. Try again in a moment.")

// Body is the JSON shape of every error response:
// {"error": {"code": "device_offline", "message": "MacBook is asleep"}}.
type Body struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Write sends err as a JSON error response. Errors that are not *Error are
// logged and reported as Internal, so no Go error text reaches the user.
func Write(w http.ResponseWriter, log *slog.Logger, err error) {
	e, ok := As(err)
	if !ok {
		log.Error("request failed", "err", err)
		e = Internal
	}
	var b Body
	b.Error.Code, b.Error.Message = e.Code, e.Message
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(b)
}
