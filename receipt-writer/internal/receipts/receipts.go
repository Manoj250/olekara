// Package receipts turns receipts into watermarks.
package receipts

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"uuid"

	"golang.org/x/sync/errgroup"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/retry"
)

// Four tries wait at most 350 ms in total, far longer than one save takes.
const headAttempts = 4

type Config struct {
	PollLimit   int
	Parallelism int
	TickMembers int
}

type Deps struct {
	Bus        bus.Consumer
	Watermarks chat.WatermarkStore
	Messages   chat.MessageStore
	Fanout     fanout.Publisher
	Members    chat.Members
	Log        *slog.Logger
}

type Service struct {
	Config
	Deps
}

func New(config Config, deps Deps) *Service { return &Service{config, deps} }

func (s *Service) Run(ctx context.Context) error { return bus.Run(ctx, s.Step) }

func (s *Service) Step(ctx context.Context) error {
	return bus.Step(ctx, s.Bus, s.PollLimit, s.handle)
}

type marks map[uuid.UUID]map[uuid.UUID]chat.Watermark

func (s *Service) handle(ctx context.Context, records []bus.Record) error {
	byChat := s.coalesce(ctx, records)
	heads, err := s.heads(ctx, byChat)
	if err != nil {
		return err
	}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(s.Parallelism)
	for chatID, byUser := range byChat {
		group.Go(func() error { return s.raise(ctx, chatID, byUser, heads[chatID]) })
	}

	return group.Wait() //nolint:wrapcheck // our own error, passed through
}

func (s *Service) coalesce(ctx context.Context, records []bus.Record) marks {
	byChat := marks{}
	for _, record := range records {
		mark, err := chat.DecodeReceipt(record.Value)
		if err != nil {
			bus.LogDropped(ctx, s.Log, record, err)

			continue
		}
		if byChat[mark.ChatID] == nil {
			byChat[mark.ChatID] = map[uuid.UUID]chat.Watermark{}
		}
		byChat[mark.ChatID][mark.UserID] = mark.Raise(byChat[mark.ChatID][mark.UserID])
	}

	return byChat
}

// heads waits a little for messages that went out live but are still being saved.
func (s *Service) heads(ctx context.Context, byChat marks) (map[uuid.UUID]int64, error) {
	var heads map[uuid.UUID]int64
	chatIDs := slices.Collect(maps.Keys(byChat))
	err := retry.UpTo(ctx, headAttempts, func(ctx context.Context) error {
		err := retry.Forever(ctx, s.Log, func(ctx context.Context) error {
			var err error
			heads, err = s.Messages.Heads(ctx, chatIDs)

			return err
		})
		if err == nil && byChat.ahead(heads) {
			return fault.ErrReceiptAhead
		}

		return err
	})
	if errors.Is(err, fault.ErrReceiptAhead) {
		return heads, nil
	}

	return heads, err
}

func (m marks) ahead(heads map[uuid.UUID]int64) bool {
	for chatID, byUser := range m {
		for _, mark := range byUser {
			if mark.Delivered > heads[chatID] {
				return true
			}
		}
	}

	return false
}

func (s *Service) raise(
	ctx context.Context, chatID uuid.UUID, byUser map[uuid.UUID]chat.Watermark, head int64,
) error {
	for userID, mark := range byUser {
		mark.Delivered, mark.Read = min(mark.Delivered, head), min(mark.Read, head)
		byUser[userID] = mark
		err := retry.Forever(ctx, s.Log, func(ctx context.Context) error {
			return s.Watermarks.RaiseWatermark(ctx, mark)
		})
		if err != nil {
			return err
		}
	}
	if err := s.publish(ctx, chatID, byUser); err != nil {
		s.Log.LogAttrs(ctx, slog.LevelWarn, "live ticks failed, history will serve them",
			slog.String("code", fault.From(err).Code), slog.String("chat_id", chatID.String()))
	}

	return nil
}

func (s *Service) publish(
	ctx context.Context, chatID uuid.UUID, byUser map[uuid.UUID]chat.Watermark,
) error {
	_, tooMany, err := s.Members.MemberPage(ctx, chatID, uuid.Nil(), s.TickMembers)
	if err != nil || tooMany {
		return err
	}
	for _, mark := range byUser {
		for _, receipt := range ticks(mark) {
			event := &events.ChatEvent{Event: &events.ChatEvent_Watermark{Watermark: receipt}}
			payload := chat.Marshal(event)
			err := fanout.Send(ctx, s.Fanout, fanout.ChatChannel(chatID), payload)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func ticks(mark chat.Watermark) []*events.Receipt {
	var receipts []*events.Receipt
	if mark.Read > 0 {
		receipts = append(receipts, mark.Receipt(events.ReceiptKind_RECEIPT_KIND_READ))
	}
	if mark.Delivered > mark.Read {
		receipts = append(receipts, mark.Receipt(events.ReceiptKind_RECEIPT_KIND_DELIVERED))
	}

	return receipts
}
