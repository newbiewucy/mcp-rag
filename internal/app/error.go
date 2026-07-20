package app

import "fmt"

type ErrorCode string

const (
	ErrInvalidArgument ErrorCode = "INVALID_ARGUMENT"
	ErrBookRequired    ErrorCode = "BOOK_REQUIRED"
	ErrBookNotFound    ErrorCode = "BOOK_NOT_FOUND"
	ErrNotImplemented  ErrorCode = "NOT_IMPLEMENTED"
	ErrInternal        ErrorCode = "INTERNAL"
)

type Error struct {
	Code        ErrorCode `json:"code"`
	Message     string    `json:"message"`
	Recoverable bool      `json:"recoverable"`
	Suggestion  string    `json:"suggestion,omitempty"`
}

func (e Error) Error() string {
	if e.Suggestion == "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Suggestion)
}

func NewError(code ErrorCode, message string, recoverable bool, suggestion string) Error {
	return Error{
		Code:        code,
		Message:     message,
		Recoverable: recoverable,
		Suggestion:  suggestion,
	}
}
