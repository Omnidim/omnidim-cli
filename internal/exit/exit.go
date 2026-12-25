package exit

import "errors"

type Code int

const (
	APIError          Code = 1
	NotSignedIn       Code = 2
	WrongInput        Code = 3
	NeedsConfirmation Code = 4
	Interrupted       Code = 130
)

var kinds = map[Code]string{
	APIError: "api_error", NotSignedIn: "not_signed_in", WrongInput: "wrong_input",
	NeedsConfirmation: "needs_confirmation", Interrupted: "interrupted",
}

type Error struct {
	Code      Code
	Message   string
	Hint      string
	RequestID string
	Passing   bool
	Unclear   bool
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Kind() string { return kinds[e.Code] }

func Stopped() *Error { return &Error{Code: Interrupted, Message: "stopped"} }

func Input(message, hint string) *Error {
	return &Error{Code: WrongInput, Message: message, Hint: hint}
}

func From(err error) *Error {
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	return &Error{Code: APIError, Message: err.Error()}
}
