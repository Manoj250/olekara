package chat

import (
	"context"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/service"
)

// LoadTickMembers is the largest chat that shows who has read what: the cost is members squared.
func LoadTickMembers(env *service.Env) int { return env.Number("TICK_MEMBERS", 50) }

type Message struct {
	ChatID    uuid.UUID
	MsgID     uuid.UUID
	SenderID  uuid.UUID
	Seq       int64
	Payload   []byte
	CreatedAt time.Time
}

type Watermark struct {
	ChatID    uuid.UUID
	UserID    uuid.UUID
	Delivered int64
	Read      int64
}

// Raise merges two watermarks: each side only moves up, and reading implies delivery.
func (w Watermark) Raise(other Watermark) Watermark {
	w.Read = max(w.Read, other.Read)
	w.Delivered = max(w.Delivered, other.Delivered, w.Read)

	return w
}

// Members is answered by iam, the only owner of membership.
type Members interface {
	// MemberPage returns the members after a cursor, and whether more follow.
	MemberPage(ctx context.Context, chatID, after uuid.UUID, limit int) ([]uuid.UUID, bool, error)
}

type MessageStore interface {
	Heads(ctx context.Context, chatIDs []uuid.UUID) (map[uuid.UUID]int64, error)
	FindSeqs(ctx context.Context, chatID uuid.UUID, msgIDs []uuid.UUID) (map[uuid.UUID]int64, error)
	PutMessages(ctx context.Context, messages []Message) error
	PutIDs(ctx context.Context, messages []Message) error
	RaiseHead(ctx context.Context, chatID uuid.UUID, seq int64) error
	// After and Before both return ascending seq.
	After(ctx context.Context, chatID uuid.UUID, seq int64, limit int) ([]Message, error)
	Before(ctx context.Context, chatID uuid.UUID, seq int64, limit int) ([]Message, error)
}

type WatermarkStore interface {
	RaiseWatermark(ctx context.Context, watermark Watermark) error
	Watermark(ctx context.Context, chatID, userID uuid.UUID) (Watermark, error)
	Watermarks(ctx context.Context, chatID uuid.UUID, limit int) ([]Watermark, error)
}
