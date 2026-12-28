package iam

import (
	"context"
	"errors"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/fault"
)

type NewChat struct {
	Kind    Kind
	Title   string
	Members []uuid.UUID
}

type ChatChange struct {
	Title     *string
	AddPolicy *Policy
}

// CreateChat also reports whether the chat is new.
func (s *Service) CreateChat(
	ctx context.Context, creator uuid.UUID, request NewChat,
) (Chat, bool, error) {
	if !s.allows(request.Kind) {
		return Chat{}, false, fault.ErrChatKindDisabled
	}
	role := RoleAdmin
	if request.Kind == KindDirect {
		if len(request.Members) != 1 || request.Members[0] == creator {
			return Chat{}, false, fault.ErrRequestInvalid
		}
		role, request.Title = RoleMember, ""
	}
	chat := Chat{
		ID: uuid.NewV7(), Kind: request.Kind, Title: request.Title, AddPolicy: PolicyAdmins,
		CreatorID: creator, CreatedAt: s.now(),
	}
	members := append(s.joining(creator), s.joining(request.Members...)...)
	members[0].Role = role

	return s.Store.CreateChat(ctx, chat, members)
}

func (s *Service) joining(users ...uuid.UUID) []Member {
	members := make([]Member, len(users))
	for i, userID := range users {
		members[i] = Member{UserID: userID, Role: RoleMember, JoinedAt: s.now()}
	}

	return members
}

func (s *Service) UpdateChat(
	ctx context.Context, caller, chatID uuid.UUID, change ChatChange,
) (Chat, error) {
	var chat Chat
	err := s.changeGroup(ctx, caller, chatID, func(tx ChatTx, by Member) error {
		if by.Role != RoleAdmin {
			return fault.ErrChatAdminRequired
		}
		chat = tx.Chat()
		if change.Title != nil {
			chat.Title = *change.Title
		}
		if change.AddPolicy != nil {
			chat.AddPolicy = *change.AddPolicy
		}

		return tx.Update(ctx, chat)
	})

	return chat, err
}

func (s *Service) AddMembers(
	ctx context.Context, caller, chatID uuid.UUID, users []uuid.UUID,
) error {
	var added []uuid.UUID
	err := s.changeGroup(ctx, caller, chatID, func(tx ChatTx, by Member) error {
		if by.Role != RoleAdmin && tx.Chat().AddPolicy != PolicyMembers {
			return fault.ErrChatAdminRequired
		}
		var err error
		added, err = tx.Add(ctx, s.joining(users...))

		return err
	})
	if err != nil {
		return err
	}
	s.announceAccess(ctx, chatID, added...)

	return nil
}

func (s *Service) SetRole(
	ctx context.Context, caller, chatID, userID uuid.UUID, role Role,
) error {
	return s.changeGroup(ctx, caller, chatID, func(tx ChatTx, by Member) error {
		if by.Role != RoleAdmin {
			return fault.ErrChatAdminRequired
		}
		if role != RoleAdmin && tx.Chat().CreatorID == userID {
			return fault.ErrChatCreatorFixed
		}
		if err := tx.SetRole(ctx, userID, role); err != nil {
			return err
		}

		return keepAnAdmin(ctx, tx)
	})
}

func (s *Service) RemoveMember(ctx context.Context, caller, chatID, userID uuid.UUID) error {
	err := s.changeGroup(ctx, caller, chatID, func(tx ChatTx, by Member) error {
		leaving := caller == userID
		if !leaving && by.Role != RoleAdmin {
			return fault.ErrChatAdminRequired
		}
		if !leaving && tx.Chat().CreatorID == userID {
			return fault.ErrChatCreatorFixed
		}
		if err := tx.Remove(ctx, userID); err != nil {
			return err
		}

		return keepAnAdmin(ctx, tx)
	})
	if err != nil {
		return err
	}
	s.announceAccess(ctx, chatID, userID)

	return nil
}

func (s *Service) changeGroup(
	ctx context.Context, caller, chatID uuid.UUID, change func(ChatTx, Member) error,
) error {
	return s.Store.ChangeChat(ctx, chatID, func(tx ChatTx) error {
		by, err := tx.Member(ctx, caller)
		if errors.Is(err, fault.ErrMemberNotFound) {
			return fault.ErrChatNotFound
		}
		if err != nil {
			return err
		}
		if tx.Chat().Kind == KindDirect {
			return fault.ErrChatNotGroup
		}

		return change(tx, by)
	})
}

func keepAnAdmin(ctx context.Context, tx ChatTx) error {
	if has, err := tx.HasAdmin(ctx); has || err != nil {
		return err
	}
	oldest, err := tx.Oldest(ctx)
	if errors.Is(err, fault.ErrMemberNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	return tx.SetRole(ctx, oldest.UserID, RoleAdmin)
}

func (s *Service) Block(ctx context.Context, caller, userID uuid.UUID) error {
	return s.changeBlock(ctx, s.Store.Block, caller, userID)
}

func (s *Service) Unblock(ctx context.Context, caller, userID uuid.UUID) error {
	return s.changeBlock(ctx, s.Store.Unblock, caller, userID)
}

func (s *Service) changeBlock(
	ctx context.Context, change func(context.Context, uuid.UUID, uuid.UUID) error,
	caller, userID uuid.UUID,
) error {
	if err := change(ctx, caller, userID); err != nil {
		return err
	}
	direct, err := s.Store.DirectChat(ctx, caller, userID)
	if errors.Is(err, fault.ErrChatNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.announceAccess(ctx, direct.ID, caller, userID)

	return nil
}
