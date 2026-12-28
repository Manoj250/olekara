// Package gateway serves history, the home screen, and sending without a WebSocket.
package gateway

import (
	"context"
	"net/http"
	"uuid"

	"golang.org/x/sync/errgroup"

	api "github.com/Manoj250/olekara/api-gateway/internal/gatewayapi"
	"github.com/Manoj250/olekara/api-gateway/internal/limit"
	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	iamclient "github.com/Manoj250/olekara/libs/go/iamclient"
)

type Config struct {
	TickMembers int
	// Parallelism caps the store reads one inbox request may run at once.
	Parallelism int
	Sends       limit.Config
	// BroadcastSends is slow mode: it applies on top of Sends.
	BroadcastSends limit.Config
}

type IAM interface {
	chat.Members
	Verify(ctx context.Context, token string) (httpserver.Caller, error)
	Access(ctx context.Context, chatID, userID uuid.UUID) (iamclient.Access, error)
	UserChats(
		ctx context.Context, userID uuid.UUID, after *uuid.UUID, limit int,
	) ([]commonapi.Chat, *uuid.UUID, error)
}

type Deps struct {
	Messages   chat.MessageStore
	Watermarks chat.WatermarkStore
	Producer   bus.Producer
	IAM        IAM
	Clock      clock.Clock
}

type service struct {
	Config
	Deps

	sends          *limit.Limiter
	broadcastSends *limit.Limiter
}

func NewHandler(config Config, deps Deps, options httpserver.Options) http.Handler {
	options.Auth = httpserver.Auth{"bearer": httpserver.Bearer(deps.IAM.Verify)}
	service := &service{
		config, deps, limit.New(config.Sends, deps.Clock), limit.New(config.BroadcastSends, deps.Clock),
	}
	strict := api.NewStrictHandlerWithOptions(service, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: options.Reject, ResponseErrorHandlerFunc: options.Fail,
	})
	routes := api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
		ErrorHandlerFunc: options.Reject,
	})

	return httpserver.NewHandler(httpserver.MustSpec(api.GetSpec()), routes, options)
}

func (s *service) SendMessage(
	ctx context.Context, request api.SendMessageRequestObject,
) (api.SendMessageResponseObject, error) {
	sender := httpserver.CallerFrom(ctx).UserID
	if err := s.sends.Take(sender); err != nil {
		return nil, err
	}
	access, err := s.IAM.Access(ctx, request.ChatId, sender)
	if err != nil {
		return nil, err
	}
	if !access.CanRead {
		return nil, fault.ErrChatNotFound
	}
	if !access.CanSend {
		return nil, fault.ErrChatSendForbidden
	}
	topic := bus.TopicMessages
	if access.Kind == commonapi.Broadcast {
		topic = bus.TopicBroadcast
		err = s.broadcastSends.Take(sender)
	}
	if err != nil {
		return nil, err
	}
	message := chat.Message{
		ChatID: request.ChatId, MsgID: request.Body.MsgId, SenderID: sender,
		Payload: request.Body.Payload, CreatedAt: s.Clock.Now(),
	}
	err = s.Producer.Produce(ctx, topic, request.ChatId.String(), message.Encode())

	return api.SendMessage202Response{}, err
}

func (s *service) ListInbox(
	ctx context.Context, request api.ListInboxRequestObject,
) (api.ListInboxResponseObject, error) {
	userID := httpserver.CallerFrom(ctx).UserID
	chats, next, err := s.IAM.UserChats(ctx, userID, request.Params.After, *request.Params.Limit)
	if err != nil {
		return nil, err
	}
	chatIDs := make([]uuid.UUID, len(chats))
	for i, row := range chats {
		chatIDs[i] = row.ChatId
	}
	heads, err := s.Messages.Heads(ctx, chatIDs)
	if err != nil {
		return nil, err
	}
	items := make([]api.InboxItem, len(chats))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(s.Parallelism)
	for i, row := range chats {
		group.Go(func() error {
			var err error
			items[i], err = s.inboxItem(ctx, userID, row, heads[row.ChatId])

			return err
		})
	}

	if err := group.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // our own error, passed through
	}

	return api.ListInbox200JSONResponse{Items: items, Next: next}, nil
}

func (s *service) inboxItem(
	ctx context.Context, userID uuid.UUID, row commonapi.Chat, head int64,
) (api.InboxItem, error) {
	item := api.InboxItem{Chat: row, LastSeq: head}
	if head == 0 {
		return item, nil
	}
	newest, err := s.Messages.Before(ctx, row.ChatId, head+1, 1)
	if err != nil {
		return item, err
	}
	if len(newest) > 0 {
		item.LastMessage = new(messageBody(newest[0]))
	}
	if row.Kind == commonapi.Broadcast {
		return item, nil
	}
	mark, err := s.Watermarks.Watermark(ctx, row.ChatId, userID)
	item.UnreadCount = head - mark.Read

	return item, err
}
