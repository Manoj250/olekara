package retry_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/retry"
)

func failing(times int, err error) (func(context.Context) error, *int) {
	calls := 0

	return func(context.Context) error {
		calls++
		if calls <= times {
			return err
		}

		return nil
	}, &calls
}

func forever(ctx context.Context, operation func(context.Context) error) error {
	return retry.Forever(ctx, slog.New(slog.DiscardHandler), operation)
}

func TestRetriesUntilItWorks(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		operation, calls := failing(5, fault.ErrStoreTimeout)
		if err := forever(t.Context(), operation); err != nil || *calls != 6 {
			t.Errorf("err = %v after %d calls, want none after 6", err, *calls)
		}
	})
}

func TestGivesUpAfterTheLastAttempt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		operation, calls := failing(9, fault.ErrFanoutUnavailable)
		err := retry.UpTo(t.Context(), 3, operation)
		if !errors.Is(err, fault.ErrFanoutUnavailable) || *calls != 3 {
			t.Errorf("err = %v after %d calls, want the fault after 3", err, *calls)
		}
	})
}

func TestDoesNotRetryAPermanentFault(t *testing.T) {
	t.Parallel()
	operation, calls := failing(9, fault.ErrChatNotFound)
	if err := forever(t.Context(), operation); err == nil || *calls != 1 {
		t.Errorf("err = %v after %d calls, want the fault after 1", err, *calls)
	}
}

func TestStopsWaitingWhenCancelled(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		operation, _ := failing(1_000_000, fault.ErrStoreTimeout)
		err := forever(ctx, operation)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want deadline exceeded", err)
		}
	})
}
