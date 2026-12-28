package fault

import "errors"

type Error struct {
	Code      string
	Message   string
	Retryable bool
	cause     error
}

func (e *Error) Error() string {
	if e.cause == nil {
		return e.Code + ": " + e.Message
	}

	return e.Code + ": " + e.Message + ": " + e.cause.Error()
}

func (e *Error) Unwrap() error { return e.cause }

func (e *Error) Is(target error) bool {
	other, ok := errors.AsType[*Error](target)

	return ok && other.Code == e.Code
}

func (e *Error) Wrap(cause error) error {
	wrapped := *e
	wrapped.cause = cause

	return &wrapped
}

// From hides anything that is not a fault, so internals never reach a client.
func From(err error) *Error {
	if known, ok := errors.AsType[*Error](err); ok {
		return known
	}

	return ErrInternal
}
