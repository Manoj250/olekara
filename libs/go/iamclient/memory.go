package iamclient

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/faults"
	"github.com/Manoj250/olekara/libs/go/httpserver"
)

// Memory passes the same contract suite as the real service, see iamclienttest.
type Memory struct {
	faults.Guard

	callers map[string]httpserver.Caller
	chats   map[uuid.UUID]*memoryChat
}

type memoryChat struct {
	commonapi.Chat

	members []uuid.UUID
	blocked bool
}

func NewMemory() *Memory {
	return &Memory{
		callers: map[string]httpserver.Caller{}, chats: map[uuid.UUID]*memoryChat{},
	}
}

// LogIn returns the token of a new user.
func (m *Memory) LogIn() (string, uuid.UUID) {
	token, caller := uuid.NewV7().String(), httpserver.Caller{
		UserID: uuid.NewV7(), SessionID: uuid.NewV7(), DeviceID: uuid.NewV7(),
		ExpiresAt: time.UnixMilli(1<<42 - 1),
	}
	m.Always(func() { m.callers[token] = caller })

	return token, caller.UserID
}

func (m *Memory) AddChat(kind commonapi.ChatKind, users ...uuid.UUID) uuid.UUID {
	chat := &memoryChat{members: slices.SortedFunc(slices.Values(users), uuid.UUID.Compare)}
	chat.ChatId, chat.Kind, chat.AddPolicy = uuid.NewV7(), kind, commonapi.Admins
	m.Always(func() { m.chats[chat.ChatId] = chat })

	return chat.ChatId
}

func (m *Memory) Block(chatID uuid.UUID) { m.Always(func() { m.chats[chatID].blocked = true }) }

func (m *Memory) Verify(ctx context.Context, token string) (httpserver.Caller, error) {
	var caller httpserver.Caller
	err := m.Run(ctx, "Verify", func() error {
		var ok bool
		if caller, ok = m.callers[token]; !ok {
			return fault.ErrTokenInvalid
		}

		return nil
	})

	return caller, err
}

func (m *Memory) Access(ctx context.Context, chatID, userID uuid.UUID) (Access, error) {
	var access Access
	err := m.Run(ctx, "Access", func() error {
		chat, ok := m.chats[chatID]
		if ok && (chat.Kind == commonapi.Broadcast || slices.Contains(chat.members, userID)) {
			access = Access{CanRead: true, CanSend: !chat.blocked, Kind: chat.Kind}
		}

		return nil
	})

	return access, err
}

func (m *Memory) UserChats(
	ctx context.Context, userID uuid.UUID, after *uuid.UUID, limit int,
) ([]commonapi.Chat, *uuid.UUID, error) {
	var chats []commonapi.Chat
	var next *uuid.UUID
	err := m.Run(ctx, "UserChats", func() error {
		for _, chatID := range slices.SortedFunc(maps.Keys(m.chats), uuid.UUID.Compare) {
			chat := m.chats[chatID]
			if !slices.Contains(chat.members, userID) || after != nil && chatID.Compare(*after) <= 0 {
				continue
			}
			if len(chats) == limit {
				next = new(chats[limit-1].ChatId)

				break
			}
			chats = append(chats, chat.Chat)
		}

		return nil
	})

	return chats, next, err
}

func (m *Memory) MemberPage(
	ctx context.Context, chatID, after uuid.UUID, limit int,
) ([]uuid.UUID, bool, error) {
	var page []uuid.UUID
	more := false
	err := m.Run(ctx, "MemberPage", func() error {
		chat, ok := m.chats[chatID]
		if !ok {
			return nil
		}
		start := slices.IndexFunc(chat.members, func(member uuid.UUID) bool {
			return member.Compare(after) > 0
		})
		if start < 0 {
			return nil
		}
		end := min(start+limit, len(chat.members))
		page, more = chat.members[start:end], end < len(chat.members)

		return nil
	})

	return page, more, err
}
