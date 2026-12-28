package postgres

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func directPair(userID, otherID uuid.UUID) pair {
	if userID.Compare(otherID) > 0 {
		return pair{otherID, userID}
	}

	return pair{userID, otherID}
}

func (m *Memory) CreateChat(
	ctx context.Context, chat iam.Chat, members []iam.Member,
) (iam.Chat, bool, error) {
	created := false
	stored, err := query(ctx, m, "CreateChat", func() (iam.Chat, error) {
		row := memoryTx{chatRow{chat, map[uuid.UUID]iam.Member{}, map[uuid.UUID]bool{}}, m}
		if _, err := row.Add(ctx, members); err != nil {
			return iam.Chat{}, err
		}
		if chat.Kind == iam.KindDirect {
			key := directPair(members[0].UserID, members[1].UserID)
			if existing, ok := m.directs[key]; ok {
				return m.chats[existing].chat, nil
			}
			m.directs[key] = chat.ID
		}
		m.chats[chat.ID] = row.chatRow
		created = true

		return chat, nil
	})

	return stored, created, err
}

func (m *Memory) ChangeChat(
	ctx context.Context, chatID uuid.UUID, change func(iam.ChatTx) error,
) error {
	return m.Run(ctx, "ChangeChat", func() error {
		row, err := found(m.chats, chatID, fault.ErrChatNotFound)
		if err != nil {
			return err
		}
		tx := &memoryTx{chatRow{row.chat, maps.Clone(row.members), maps.Clone(row.banned)}, m}
		if err := change(tx); err != nil {
			return err
		}
		m.chats[chatID] = tx.chatRow

		return nil
	})
}

func (m *Memory) Chat(ctx context.Context, chatID, userID uuid.UUID) (iam.Chat, error) {
	return query(ctx, m, "Chat", func() (iam.Chat, error) {
		if _, ok := m.chats[chatID].members[userID]; !ok {
			return iam.Chat{}, fault.ErrChatNotFound
		}

		return m.chats[chatID].chat, nil
	})
}

func (m *Memory) Broadcast(ctx context.Context, chatID uuid.UUID) (iam.Chat, error) {
	return query(ctx, m, "Broadcast", func() (iam.Chat, error) {
		if m.chats[chatID].chat.Kind != iam.KindBroadcast {
			return iam.Chat{}, fault.ErrChatNotFound
		}

		return m.chats[chatID].chat, nil
	})
}

func (m *Memory) DirectChat(ctx context.Context, userID, otherID uuid.UUID) (iam.Chat, error) {
	return query(ctx, m, "DirectChat", func() (iam.Chat, error) {
		chatID, err := found(m.directs, directPair(userID, otherID), fault.ErrChatNotFound)

		return m.chats[chatID].chat, err
	})
}

func (m *Memory) Members(
	ctx context.Context, chatID uuid.UUID, page iam.Page,
) ([]iam.Member, bool, error) {
	return paged(ctx, m, "Members", page, func() map[uuid.UUID]iam.Member {
		return m.chats[chatID].members
	})
}

func (m *Memory) UserChats(
	ctx context.Context, userID uuid.UUID, page iam.Page,
) ([]iam.Chat, bool, error) {
	return paged(ctx, m, "UserChats", page, func() map[uuid.UUID]iam.Chat {
		mine := map[uuid.UUID]iam.Chat{}
		for chatID, row := range m.chats {
			if _, ok := row.members[userID]; ok {
				mine[chatID] = row.chat
			}
		}

		return mine
	})
}

func (m *Memory) Access(ctx context.Context, checks []iam.Check) ([]iam.Access, error) {
	return query(ctx, m, "Access", func() ([]iam.Access, error) {
		answers := make([]iam.Access, len(checks))
		for i, check := range checks {
			answers[i] = m.access(m.chats[check.ChatID], check.UserID)
		}

		return answers, nil
	})
}

func (m *Memory) access(row chatRow, userID uuid.UUID) iam.Access {
	if _, ok := row.members[userID]; !ok && row.chat.Kind != iam.KindBroadcast {
		return iam.Access{}
	}
	silenced := row.banned[userID] || row.chat.Kind == iam.KindDirect && m.blocked(row.members)

	return iam.Access{CanRead: true, CanSend: !silenced, Kind: row.chat.Kind}
}

func (m *Memory) blocked(members map[uuid.UUID]iam.Member) bool {
	both := slices.Collect(maps.Keys(members))

	return m.blocks[pair{both[0], both[1]}] || m.blocks[pair{both[1], both[0]}]
}

// memoryTx works on a copy, which ChangeChat stores only when the change succeeds.
type memoryTx struct {
	chatRow

	store *Memory
}

func (t *memoryTx) Chat() iam.Chat { return t.chat }

func (t *memoryTx) Update(_ context.Context, chat iam.Chat) error {
	t.chat = chat

	return nil
}

func (t *memoryTx) Member(_ context.Context, userID uuid.UUID) (iam.Member, error) {
	return found(t.members, userID, fault.ErrMemberNotFound)
}

func (t *memoryTx) Add(_ context.Context, members []iam.Member) ([]uuid.UUID, error) {
	var added []uuid.UUID
	for _, member := range members {
		if !t.store.userIDs[member.UserID] {
			return nil, fault.ErrUserNotFound
		}
		if _, ok := t.members[member.UserID]; !ok {
			t.members[member.UserID] = member
			added = append(added, member.UserID)
		}
	}

	return added, nil
}

func (t *memoryTx) SetRole(ctx context.Context, userID uuid.UUID, role iam.Role) error {
	member, err := t.Member(ctx, userID)
	if err != nil {
		return err
	}
	member.Role = role
	t.members[userID] = member

	return nil
}

func (t *memoryTx) Remove(ctx context.Context, userID uuid.UUID) error {
	_, err := t.Member(ctx, userID)
	delete(t.members, userID)

	return err
}

func (t *memoryTx) Ban(_ context.Context, userID uuid.UUID) error {
	if !t.store.userIDs[userID] {
		return fault.ErrUserNotFound
	}
	t.banned[userID] = true

	return nil
}

func (t *memoryTx) Unban(_ context.Context, userID uuid.UUID) error {
	delete(t.banned, userID)

	return nil
}

func (t *memoryTx) HasAdmin(context.Context) (bool, error) {
	for _, member := range t.members {
		if member.Role == iam.RoleAdmin {
			return true, nil
		}
	}

	return false, nil
}

func (t *memoryTx) Oldest(context.Context) (iam.Member, error) {
	if len(t.members) == 0 {
		return iam.Member{}, fault.ErrMemberNotFound
	}
	members := slices.Collect(maps.Values(t.members))

	return slices.MinFunc(members, func(a, b iam.Member) int {
		return cmp.Or(a.JoinedAt.Compare(b.JoinedAt), a.UserID.Compare(b.UserID))
	}), nil
}
