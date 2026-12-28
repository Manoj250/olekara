package fanout

import (
	"context"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/retry"
)

// Live delivery is best effort: three quick tries, then history serves it.
const sendAttempts = 3

type Publisher interface {
	// Publish returns how many subscribers got it. Zero is normal.
	Publish(ctx context.Context, channel string, payload []byte) (int64, error)
}

func ChatChannel(chatID uuid.UUID) string { return "chat:" + chatID.String() }

func NotifyChannel(userID uuid.UUID) string { return "user:" + userID.String() + ":notify" }

func ControlChannel(userID uuid.UUID) string { return "user:" + userID.String() + ":control" }

func Send(ctx context.Context, publisher Publisher, channel string, payload []byte) error {
	return retry.UpTo(ctx, sendAttempts, func(ctx context.Context) error {
		_, err := publisher.Publish(ctx, channel, payload)

		return err
	})
}
