package iam

import (
	"context"

	api "github.com/Manoj250/olekara/iam/internal/internalapi"
	"github.com/Manoj250/olekara/libs/go/commonapi"
)

type internal struct{ service *Service }

func (h internal) VerifySession(
	ctx context.Context, request api.VerifySessionRequestObject,
) (api.VerifySessionResponseObject, error) {
	session, err := h.service.Verify(ctx, request.Body.Token)
	if err != nil {
		return nil, err
	}

	return api.VerifySession200JSONResponse{
		UserId: session.UserID, SessionId: session.ID, DeviceId: session.DeviceID,
		ExpiresAt: session.ExpiresAt,
	}, nil
}

func (h internal) FilterLiveSessions(
	ctx context.Context, request api.FilterLiveSessionsRequestObject,
) (api.FilterLiveSessionsResponseObject, error) {
	live, err := h.service.Store.LiveSessions(ctx, request.Body.SessionIds, h.service.now())
	if err != nil {
		return nil, err
	}

	return api.FilterLiveSessions200JSONResponse{SessionIds: mapped(live, itself)}, nil
}

func (h internal) CheckAccess(
	ctx context.Context, request api.CheckAccessRequestObject,
) (api.CheckAccessResponseObject, error) {
	checks := mapped(request.Body.Checks, func(check api.AccessCheck) Check {
		return Check{ChatID: check.ChatId, UserID: check.UserId}
	})
	answers, err := h.service.Store.Access(ctx, checks)
	if err != nil {
		return nil, err
	}

	return api.CheckAccess200JSONResponse{Answers: mapped(answers, accessBody)}, nil
}

func accessBody(access Access) api.Access {
	body := api.Access{CanRead: access.CanRead, CanSend: access.CanSend}
	if access.CanRead {
		body.Kind = new(commonapi.ChatKind(access.Kind))
	}

	return body
}

func (h internal) ListMemberIDs(
	ctx context.Context, request api.ListMemberIDsRequestObject,
) (api.ListMemberIDsResponseObject, error) {
	page := pageOf(request.Params.After, request.Params.Limit)
	members, more, err := h.service.Store.Members(ctx, request.ChatId, page)
	if err != nil {
		return nil, err
	}

	return api.ListMemberIDs200JSONResponse{
		UserIds: mapped(members, Member.id), Next: next(members, more, Member.id),
	}, nil
}

func (h internal) ListUserChats(
	ctx context.Context, request api.ListUserChatsRequestObject,
) (api.ListUserChatsResponseObject, error) {
	page := pageOf(request.Params.After, request.Params.Limit)
	chats, more, err := h.service.Store.UserChats(ctx, request.UserId, page)
	if err != nil {
		return nil, err
	}

	return api.ListUserChats200JSONResponse{
		Chats: mapped(chats, chatBody), Next: next(chats, more, Chat.id),
	}, nil
}
