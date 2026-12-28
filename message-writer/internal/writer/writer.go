// Package writer numbers, publishes and saves every message.
package writer

import (
	"context"
	"log/slog"
	"uuid"

	"golang.org/x/sync/errgroup"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/retry"
)

type Config struct {
	PollLimit   int
	Parallelism int
	MemberPage  int
}

type Deps struct {
	Bus     bus.Consumer
	Store   chat.MessageStore
	Fanout  fanout.Publisher
	Members chat.Members
	Log     *slog.Logger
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

func (s *Service) handle(ctx context.Context, records []bus.Record) error {
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(s.Parallelism)
	for chatID, messages := range s.decode(ctx, records) {
		group.Go(func() error { return s.deliver(ctx, chatID, messages) })
	}

	return group.Wait() //nolint:wrapcheck // our own error, passed through
}

func (s *Service) decode(
	ctx context.Context, records []bus.Record,
) map[uuid.UUID][]chat.Message {
	byChat := map[uuid.UUID][]chat.Message{}
	for _, record := range records {
		message, err := chat.DecodeMessage(record.Value)
		if err != nil {
			bus.LogDropped(ctx, s.Log, record, err)

			continue
		}
		byChat[message.ChatID] = append(byChat[message.ChatID], message)
	}

	return byChat
}

func (s *Service) deliver(ctx context.Context, chatID uuid.UUID, messages []chat.Message) error {
	fresh, head, err := s.number(ctx, chatID, messages)
	if err != nil {
		return err
	}
	if len(fresh) > 0 {
		if err := s.publish(ctx, chatID, fresh); err != nil {
			s.Log.LogAttrs(ctx, slog.LevelWarn, "live delivery failed, history will serve it",
				slog.String("code", fault.From(err).Code), slog.String("chat_id", chatID.String()))
		}
	}

	return s.save(ctx, chatID, fresh, head)
}

// number keeps the log's order, so a replay after a crash gives every message the same seq.
func (s *Service) number(
	ctx context.Context, chatID uuid.UUID, messages []chat.Message,
) ([]chat.Message, int64, error) {
	stored, head, err := s.stored(ctx, chatID, messages)
	if err != nil {
		return nil, 0, err
	}
	fresh := make([]chat.Message, 0, len(messages))
	for _, message := range messages {
		if seq, ok := stored[message.MsgID]; ok {
			head = max(head, seq)

			continue
		}
		head++
		message.Seq = head
		stored[message.MsgID] = head
		fresh = append(fresh, message)
	}

	return fresh, head, nil
}

func (s *Service) stored(
	ctx context.Context, chatID uuid.UUID, messages []chat.Message,
) (map[uuid.UUID]int64, int64, error) {
	var seqs map[uuid.UUID]int64
	var head int64
	msgIDs := make([]uuid.UUID, len(messages))
	for i, message := range messages {
		msgIDs[i] = message.MsgID
	}
	err := retry.Forever(ctx, s.Log, func(ctx context.Context) error {
		heads, err := s.Store.Heads(ctx, []uuid.UUID{chatID})
		if err != nil {
			return err
		}
		head = heads[chatID]
		seqs, err = s.Store.FindSeqs(ctx, chatID, msgIDs)

		return err
	})

	return seqs, head, err
}

// save finishes each write before the next: a stored id then proves a stored message.
func (s *Service) save(
	ctx context.Context, chatID uuid.UUID, messages []chat.Message, head int64,
) error {
	for _, write := range []func(context.Context) error{
		func(ctx context.Context) error { return s.Store.PutMessages(ctx, messages) },
		func(ctx context.Context) error { return s.Store.PutIDs(ctx, messages) },
		func(ctx context.Context) error { return s.Store.RaiseHead(ctx, chatID, head) },
	} {
		if err := retry.Forever(ctx, s.Log, write); err != nil {
			return err
		}
	}

	return nil
}
