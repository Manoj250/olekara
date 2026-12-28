package iam

import (
	"context"
	"errors"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/fault"
)

func (s *Service) FindChat(ctx context.Context, caller, chatID uuid.UUID) (Chat, error) {
	chat, err := s.Store.Chat(ctx, chatID, caller)
	if errors.Is(err, fault.ErrChatNotFound) {
		return s.Store.Broadcast(ctx, chatID)
	}

	return chat, err
}

func (s *Service) Ban(ctx context.Context, caller, chatID, userID uuid.UUID) error {
	return s.changeBan(ctx, ChatTx.Ban, caller, chatID, userID)
}

func (s *Service) Unban(ctx context.Context, caller, chatID, userID uuid.UUID) error {
	return s.changeBan(ctx, ChatTx.Unban, caller, chatID, userID)
}

func (s *Service) changeBan(
	ctx context.Context, change func(ChatTx, context.Context, uuid.UUID) error,
	caller, chatID, userID uuid.UUID,
) error {
	err := s.changeGroup(ctx, caller, chatID, func(tx ChatTx, by Member) error {
		if by.Role != RoleAdmin {
			return fault.ErrChatAdminRequired
		}
		if tx.Chat().Kind != KindBroadcast {
			return fault.ErrChatNotBroadcast
		}
		if tx.Chat().CreatorID == userID {
			return fault.ErrChatCreatorFixed
		}

		return change(tx, ctx, userID)
	})
	if err != nil {
		return err
	}
	s.announceAccess(ctx, chatID, userID)

	return nil
}
