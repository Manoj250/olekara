package gateway

import (
	"context"
	"uuid"

	api "github.com/Manoj250/olekara/api-gateway/internal/gatewayapi"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
)

func (s *service) ListMessages(
	ctx context.Context, request api.ListMessagesRequestObject,
) (api.ListMessagesResponseObject, error) {
	if request.Params.AfterSeq != nil && request.Params.BeforeSeq != nil {
		return nil, fault.ErrRequestInvalid
	}
	access, err := s.IAM.Access(ctx, request.ChatId, httpserver.CallerFrom(ctx).UserID)
	if err != nil {
		return nil, err
	}
	if !access.CanRead {
		return nil, fault.ErrChatNotFound
	}
	page, err := s.page(ctx, request.ChatId, access.Kind, request.Params)

	return api.ListMessages200JSONResponse(page), err
}

func (s *service) page(
	ctx context.Context, chatID uuid.UUID, kind commonapi.ChatKind, params api.ListMessagesParams,
) (api.MessagePage, error) {
	limit := *params.Limit
	if params.AfterSeq != nil {
		messages, err := s.Messages.After(ctx, chatID, *params.AfterSeq, limit+1)

		return pageBody(messages[:min(limit, len(messages))], len(messages) > limit), err
	}
	if params.BeforeSeq != nil {
		return s.before(ctx, chatID, *params.BeforeSeq, limit)
	}
	heads, err := s.Messages.Heads(ctx, []uuid.UUID{chatID})
	if err != nil {
		return api.MessagePage{}, err
	}
	page, err := s.before(ctx, chatID, heads[chatID]+1, limit)
	if err != nil || kind == commonapi.Broadcast {
		return page, err
	}
	page.Watermarks, err = s.watermarks(ctx, chatID)

	return page, err
}

func (s *service) before(
	ctx context.Context, chatID uuid.UUID, seq int64, limit int,
) (api.MessagePage, error) {
	messages, err := s.Messages.Before(ctx, chatID, seq, limit+1)

	return pageBody(messages[max(0, len(messages)-limit):], len(messages) > limit), err
}

func (s *service) watermarks(ctx context.Context, chatID uuid.UUID) (*[]api.Watermark, error) {
	_, tooMany, err := s.IAM.MemberPage(ctx, chatID, uuid.Nil(), s.TickMembers)
	if err != nil || tooMany {
		return nil, err
	}
	marks, err := s.Watermarks.Watermarks(ctx, chatID, s.TickMembers)
	bodies := make([]api.Watermark, len(marks))
	for i, mark := range marks {
		bodies[i] = api.Watermark{
			UserId: mark.UserID, LastDeliveredSeq: mark.Delivered, LastReadSeq: mark.Read,
		}
	}

	return &bodies, err
}

func pageBody(messages []chat.Message, more bool) api.MessagePage {
	bodies := make([]api.Message, len(messages))
	for i, message := range messages {
		bodies[i] = messageBody(message)
	}

	return api.MessagePage{Messages: bodies, HasMore: more}
}

func messageBody(message chat.Message) api.Message {
	return api.Message{
		Seq: message.Seq, MsgId: message.MsgID, SenderId: message.SenderID,
		Payload: message.Payload, CreatedAt: message.CreatedAt,
	}
}
