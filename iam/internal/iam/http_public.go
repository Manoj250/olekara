package iam

import (
	"context"
	"uuid"

	api "github.com/Manoj250/olekara/iam/internal/publicapi"
	"github.com/Manoj250/olekara/libs/go/httpserver"
)

type public struct{ service *Service }

func (h public) SignUp(
	ctx context.Context, request api.SignUpRequestObject,
) (api.SignUpResponseObject, error) {
	user, err := h.service.SignUp(ctx, request.Body.Username, request.Body.Password)
	if err != nil {
		return nil, err
	}

	return api.SignUp201JSONResponse{UserId: user.ID, Username: user.Username}, nil
}

func (h public) FindUser(
	ctx context.Context, request api.FindUserRequestObject,
) (api.FindUserResponseObject, error) {
	user, err := h.service.Store.UserByName(ctx, request.Params.Username)
	if err != nil {
		return nil, err
	}

	return api.FindUser200JSONResponse{UserId: user.ID, Username: user.Username}, nil
}

func (h public) LogIn(
	ctx context.Context, request api.LogInRequestObject,
) (api.LogInResponseObject, error) {
	token, session, err := h.service.LogIn(ctx, Login{
		Username: request.Body.Username, Password: request.Body.Password,
		DeviceID: request.Body.DeviceId, DeviceName: request.Body.DeviceName,
	})
	if err != nil {
		return nil, err
	}

	return api.LogIn201JSONResponse{
		Token: token, UserId: session.UserID, Session: sessionBody(session.ID)(session),
	}, nil
}

func sessionBody(current uuid.UUID) func(Session) api.Session {
	return func(session Session) api.Session {
		return api.Session{
			SessionId: session.ID, DeviceId: session.DeviceID, DeviceName: session.DeviceName,
			CreatedAt: session.CreatedAt, ExpiresAt: session.ExpiresAt,
			Current: session.ID == current,
		}
	}
}

func (h public) ListSessions(
	ctx context.Context, _ api.ListSessionsRequestObject,
) (api.ListSessionsResponseObject, error) {
	sessions, err := h.service.Store.Sessions(ctx, caller(ctx), h.service.now())
	if err != nil {
		return nil, err
	}
	body := sessionBody(httpserver.CallerFrom(ctx).SessionID)

	return api.ListSessions200JSONResponse{Sessions: mapped(sessions, body)}, nil
}

func (h public) LogOut(
	ctx context.Context, request api.LogOutRequestObject,
) (api.LogOutResponseObject, error) {
	return api.LogOut204Response{}, h.service.LogOut(ctx, caller(ctx), request.SessionId)
}

func (h public) LogOutEverywhere(
	ctx context.Context, _ api.LogOutEverywhereRequestObject,
) (api.LogOutEverywhereResponseObject, error) {
	return api.LogOutEverywhere204Response{}, h.service.LogOutEverywhere(ctx, caller(ctx))
}

func (h public) CreateChat(
	ctx context.Context, request api.CreateChatRequestObject,
) (api.CreateChatResponseObject, error) {
	wanted := NewChat{Kind: Kind(request.Body.Kind), Members: request.Body.MemberIds}
	if request.Body.Title != nil {
		wanted.Title = *request.Body.Title
	}
	chat, created, err := h.service.CreateChat(ctx, caller(ctx), wanted)
	if err != nil {
		return nil, err
	}
	if !created {
		return api.CreateChat200JSONResponse(chatBody(chat)), nil
	}

	return api.CreateChat201JSONResponse(chatBody(chat)), nil
}

func (h public) GetChat(
	ctx context.Context, request api.GetChatRequestObject,
) (api.GetChatResponseObject, error) {
	chat, err := h.service.FindChat(ctx, caller(ctx), request.ChatId)
	if err != nil {
		return nil, err
	}

	return api.GetChat200JSONResponse(chatBody(chat)), nil
}

func (h public) UpdateChat(
	ctx context.Context, request api.UpdateChatRequestObject,
) (api.UpdateChatResponseObject, error) {
	chat, err := h.service.UpdateChat(ctx, caller(ctx), request.ChatId, ChatChange{
		Title: request.Body.Title, AddPolicy: (*Policy)(request.Body.AddPolicy),
	})
	if err != nil {
		return nil, err
	}

	return api.UpdateChat200JSONResponse(chatBody(chat)), nil
}

func (h public) ListMembers(
	ctx context.Context, request api.ListMembersRequestObject,
) (api.ListMembersResponseObject, error) {
	if _, err := h.service.Store.Chat(ctx, request.ChatId, caller(ctx)); err != nil {
		return nil, err
	}
	page := pageOf(request.Params.After, request.Params.Limit)
	members, more, err := h.service.Store.Members(ctx, request.ChatId, page)
	if err != nil {
		return nil, err
	}

	return api.ListMembers200JSONResponse{
		Members: mapped(members, func(member Member) api.Member {
			return api.Member{
				UserId: member.UserID, Role: api.Role(member.Role), JoinedAt: member.JoinedAt,
			}
		}),
		Next: next(members, more, Member.id),
	}, nil
}

func (h public) AddMembers(
	ctx context.Context, request api.AddMembersRequestObject,
) (api.AddMembersResponseObject, error) {
	return api.AddMembers204Response{},
		h.service.AddMembers(ctx, caller(ctx), request.ChatId, request.Body.UserIds)
}

func (h public) SetRole(
	ctx context.Context, request api.SetRoleRequestObject,
) (api.SetRoleResponseObject, error) {
	role := Role(request.Body.Role)

	return api.SetRole204Response{},
		h.service.SetRole(ctx, caller(ctx), request.ChatId, request.UserId, role)
}

func (h public) RemoveMember(
	ctx context.Context, request api.RemoveMemberRequestObject,
) (api.RemoveMemberResponseObject, error) {
	return api.RemoveMember204Response{},
		h.service.RemoveMember(ctx, caller(ctx), request.ChatId, request.UserId)
}

func (h public) BanUser(
	ctx context.Context, request api.BanUserRequestObject,
) (api.BanUserResponseObject, error) {
	return api.BanUser204Response{},
		h.service.Ban(ctx, caller(ctx), request.ChatId, request.UserId)
}

func (h public) UnbanUser(
	ctx context.Context, request api.UnbanUserRequestObject,
) (api.UnbanUserResponseObject, error) {
	return api.UnbanUser204Response{},
		h.service.Unban(ctx, caller(ctx), request.ChatId, request.UserId)
}

func (h public) ListBlocks(
	ctx context.Context, request api.ListBlocksRequestObject,
) (api.ListBlocksResponseObject, error) {
	page := pageOf(request.Params.After, request.Params.Limit)
	blocked, more, err := h.service.Store.Blocks(ctx, caller(ctx), page)
	if err != nil {
		return nil, err
	}

	return api.ListBlocks200JSONResponse{
		UserIds: mapped(blocked, itself), Next: next(blocked, more, itself),
	}, nil
}

func (h public) BlockUser(
	ctx context.Context, request api.BlockUserRequestObject,
) (api.BlockUserResponseObject, error) {
	return api.BlockUser204Response{}, h.service.Block(ctx, caller(ctx), request.UserId)
}

func (h public) UnblockUser(
	ctx context.Context, request api.UnblockUserRequestObject,
) (api.UnblockUserResponseObject, error) {
	return api.UnblockUser204Response{}, h.service.Unblock(ctx, caller(ctx), request.UserId)
}
