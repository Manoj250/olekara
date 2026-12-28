package bus

import (
	"context"
	"log/slog"

	"github.com/Manoj250/olekara/libs/go/fault"
)

// Step commits only after handle succeeds, so a crash replays the records.
func Step(
	ctx context.Context, consumer Consumer, limit int,
	handle func(context.Context, []Record) error,
) error {
	records, err := consumer.Poll(ctx, limit)
	if err != nil {
		return err
	}
	if err := handle(ctx, records); err != nil {
		return err
	}

	return consumer.Commit(ctx, records)
}

// Run returns nil once the context ends, and the error if a step fails.
func Run(ctx context.Context, step func(context.Context) error) error {
	for {
		err := step(ctx)
		if ctx.Err() != nil {
			return nil //nolint:nilerr // stopping is not a failure
		}
		if err != nil {
			return err
		}
	}
}

func LogDropped(ctx context.Context, log *slog.Logger, record Record, err error) {
	log.LogAttrs(ctx, slog.LevelError, "record dropped",
		slog.String("code", fault.From(err).Code), slog.String("topic", record.Topic),
		slog.Int("partition", record.Partition), slog.Int64("offset", record.Offset))
}
