package output

import (
	"errors"
	"fmt"
)

// Exit codes. Stable contract: never change their meaning.
const (
	ExitOK       = 0
	ExitAPI      = 1 // API or unexpected error
	ExitUsage    = 2 // bad flags/arguments
	ExitAuth     = 3 // not logged in, token expired/revoked, missing scope
	ExitNotFound = 4 // resource does not exist
	ExitRetry    = 5 // rate limited or temporary server failure
)

// Error is a typed CLI error rendered as {"error":{...}} on stderr.
type Error struct {
	Code    string `json:"code"`           // machine code, e.g. not_logged_in
	Message string `json:"message"`        // human sentence
	Hint    string `json:"hint,omitempty"` // next command to try
	Exit    int    `json:"-"`
	Err     error  `json:"-"`
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Err }

// Errorf builds an Error.
func Errorf(exit int, code, hint, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Hint: hint, Exit: exit}
}

// Usage builds a usage error (exit 2).
func Usage(format string, args ...any) *Error {
	return &Error{Code: "usage", Message: fmt.Sprintf(format, args...), Exit: ExitUsage, Hint: "run with --help"}
}

// AsError converts any error into an *Error (unknown errors exit 1).
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: "error", Message: err.Error(), Exit: ExitAPI, Err: err}
}
