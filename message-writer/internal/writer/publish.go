package writer

import (
	"context"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
)

// publish stops at the first failure: Redis being down must not hold up saving.
func (s *Service) publish(ctx context.Context, chatID uuid.UUID, messages []chat.Message) error {
	channel := fanout.ChatChannel(chatID)
	for _, message := range messages {
		event := &events.ChatEvent{Event: &events.ChatEvent_Message{Message: message.Proto()}}
		if err := fanout.Send(ctx, s.Fanout, channel, chat.Marshal(event)); err != nil {
			return err
		}
	}

	return s.notify(ctx, chatID, messages[len(messages)-1].Seq)
}

// notify sends one ping per member and batch, because the highest seq implies the rest.
func (s *Service) notify(ctx context.Context, chatID uuid.UUID, seq int64) error {
	ping := chat.Marshal(&events.Notify{ChatId: chatID.String(), Seq: seq})
	for after, more := uuid.Nil(), true; more; {
		var members []uuid.UUID
		var err error
		members, more, err = s.Members.MemberPage(ctx, chatID, after, s.MemberPage)
		if err != nil {
			return err
		}
		for _, member := range members {
			if err := fanout.Send(ctx, s.Fanout, fanout.NotifyChannel(member), ping); err != nil {
				return err
			}
			after = member
		}
	}

	return nil
}

// Nobody is who gets notified of a broadcast: only those watching learn of a message.
type Nobody struct{}

func (Nobody) MemberPage(
	context.Context, uuid.UUID, uuid.UUID, int,
) ([]uuid.UUID, bool, error) {
	return nil, false, nil
}
