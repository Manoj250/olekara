package retry

import (
	"context"
	"log/slog"
	"math"
	"math/rand/v2"
	"time"

	"github.com/Manoj250/olekara/libs/go/fault"
)

const (
	firstDelay = 50 * time.Millisecond
	maxDelay   = 5 * time.Second
	growth     = 2
)

// Forever logs each failure, because nobody above it learns that work is stuck.
func Forever(
	ctx context.Context, log *slog.Logger, operation func(context.Context) error,
) error {
	return UpTo(ctx, math.MaxInt, func(ctx context.Context) error {
		err := operation(ctx)
		if known := fault.From(err); err != nil && known.Retryable && ctx.Err() == nil {
			log.LogAttrs(ctx, slog.LevelWarn, "retrying",
				slog.String("code", known.Code), slog.String("cause", err.Error()))
		}

		return err
	})
}

// UpTo retries only faults marked retryable, so the operation must be idempotent.
func UpTo(ctx context.Context, attempts int, operation func(context.Context) error) error {
	delay := firstDelay
	for attempt := 1; ; attempt++ {
		err := operation(ctx)
		if err == nil || attempt == attempts || !fault.From(err).Retryable {
			return err
		}
		if err := wait(ctx, delay); err != nil {
			return err
		}
		delay = min(growth*delay, maxDelay)
	}
}

func wait(ctx context.Context, limit time.Duration) error {
	timer := time.NewTimer(rand.N(limit)) //nolint:gosec // jitter needs no secrecy
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // callers test for context.Canceled
	case <-timer.C:
		return nil
	}
}
