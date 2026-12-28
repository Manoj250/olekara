package fault_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Manoj250/olekara/libs/go/fault"
)

func TestWrappedFaultStillMatchesItsCode(t *testing.T) {
	t.Parallel()
	cause := errors.New("connection reset")
	err := fmt.Errorf("load chat: %w", fault.ErrStoreTimeout.Wrap(cause))

	if !errors.Is(err, fault.ErrStoreTimeout) {
		t.Error("lost its code")
	}
	if !errors.Is(err, cause) {
		t.Error("lost its cause")
	}
	if errors.Is(err, fault.ErrChatNotFound) {
		t.Error("matches another code")
	}
}

func TestFromTreatsUnknownErrorsAsInternal(t *testing.T) {
	t.Parallel()
	got := fault.From(errors.New("nil map"))

	if got.Code != fault.ErrInternal.Code || got.Message != fault.ErrInternal.Message {
		t.Errorf("From = %+v, want the internal fault without the cause in its message", got)
	}
}

func TestFromFindsTheFaultInsideAnError(t *testing.T) {
	t.Parallel()
	got := fault.From(fmt.Errorf("get: %w", fault.ErrChatNotFound))

	if got.Code != fault.ErrChatNotFound.Code {
		t.Errorf("Code = %s, want %s", got.Code, fault.ErrChatNotFound.Code)
	}
}

func TestOnlyOperationalFaultsAreRetryable(t *testing.T) {
	t.Parallel()
	if !fault.ErrStoreTimeout.Retryable {
		t.Error("a store timeout must be retryable")
	}
	if fault.ErrCredentialsInvalid.Retryable {
		t.Error("bad credentials must not be retryable")
	}
}
