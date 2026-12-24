package model

import "errors"

// Error is an ApiError. Message is written for the person watching, Hint says what to do next.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func (e *Error) Status() int {
	switch e.Code {
	case "bad_request":
		return 400
	case "not_found", "expired":
		return 404
	case "no_match", "no_sources", "not_out", "no_player", "no_ani_cli":
		return 409
	case "blocked", "offline":
		return 502
	case "timeout":
		return 504
	}
	return 500
}

func Err(code, message, hint string) *Error { return &Error{code, message, hint} }

func BadRequest(message string) *Error { return Err("bad_request", message, "") }

// AsError turns any error into one fit to show.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Err("unknown", "Something went wrong on this computer.", err.Error())
}
