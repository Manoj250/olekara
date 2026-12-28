package postgres

import (
	"context"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/postgres/queries"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func chatOf(row queries.Chat) iam.Chat {
	return iam.Chat{
		ID: row.ChatID, Kind: row.Kind, Title: row.Title, AddPolicy: row.AddPolicy,
		CreatorID: row.CreatorID, CreatedAt: row.CreatedAt,
	}
}

func memberOf(row queries.ChatMember) iam.Member {
	return iam.Member{UserID: row.UserID, Role: row.Role, JoinedAt: row.JoinedAt}
}

func (s *Store) CreateChat(
	ctx context.Context, chat iam.Chat, members []iam.Member,
) (iam.Chat, bool, error) {
	stored, created := chat, true
	err := s.transact(ctx, func(tx *queries.Queries) error {
		if chat.Kind == iam.KindDirect {
			existing, err := claimPair(ctx, tx, chat.ID, members)
			if err != nil {
				return err
			}
			if existing.ID != chat.ID {
				stored, created = existing, false

				return nil
			}
		}
		err := tx.InsertChat(ctx, queries.InsertChatParams{
			ChatID: chat.ID, Kind: chat.Kind, Title: chat.Title, AddPolicy: chat.AddPolicy,
			CreatorID: chat.CreatorID, CreatedAt: chat.CreatedAt,
		})
		if err != nil {
			return err
		}
		_, err = (&chatTx{tx, chat}).Add(ctx, members)

		return err
	})

	return stored, created, err
}

// claimPair makes a second creator wait for the first, and then find the first one's chat.
func claimPair(
	ctx context.Context, tx *queries.Queries, chatID uuid.UUID, members []iam.Member,
) (iam.Chat, error) {
	key := directPair(members[0].UserID, members[1].UserID)
	claimed, err := tx.InsertDirectChat(ctx, queries.InsertDirectChatParams{
		FirstUser: key.first, SecondUser: key.second, ChatID: chatID,
	})
	if err != nil || claimed == 1 {
		return iam.Chat{ID: chatID}, typed(err)
	}
	row, err := tx.DirectChat(ctx, queries.DirectChatParams{
		FirstUser: key.first, SecondUser: key.second,
	})

	return chatOf(row), typed(err)
}

func (s *Store) ChangeChat(
	ctx context.Context, chatID uuid.UUID, change func(iam.ChatTx) error,
) error {
	return s.transact(ctx, func(tx *queries.Queries) error {
		row, err := tx.LockChat(ctx, chatID)
		if err != nil {
			return orMissing(err, fault.ErrChatNotFound)
		}

		return change(&chatTx{tx, chatOf(row)})
	})
}

func (s *Store) Chat(ctx context.Context, chatID, userID uuid.UUID) (iam.Chat, error) {
	row, err := s.ChatOfMember(ctx, queries.ChatOfMemberParams{ChatID: chatID, UserID: userID})

	return chatOf(row), orMissing(err, fault.ErrChatNotFound)
}

func (s *Store) Broadcast(ctx context.Context, chatID uuid.UUID) (iam.Chat, error) {
	row, err := s.BroadcastChat(ctx, chatID)

	return chatOf(row), orMissing(err, fault.ErrChatNotFound)
}

func (s *Store) DirectChat(ctx context.Context, userID, otherID uuid.UUID) (iam.Chat, error) {
	key := directPair(userID, otherID)
	row, err := s.Queries.DirectChat(ctx, queries.DirectChatParams{
		FirstUser: key.first, SecondUser: key.second,
	})

	return chatOf(row), orMissing(err, fault.ErrChatNotFound)
}

func (s *Store) Members( //nolint:dupl // same shape, another query
	ctx context.Context, chatID uuid.UUID, after iam.Page,
) ([]iam.Member, bool, error) {
	rows, err := s.Queries.Members(ctx, queries.MembersParams{
		ChatID: chatID, After: after.After, PageSize: pageSize(after),
	})

	return pageOf(rows, err, after.Limit, memberOf)
}

func (s *Store) UserChats( //nolint:dupl // same shape, another query
	ctx context.Context, userID uuid.UUID, after iam.Page,
) ([]iam.Chat, bool, error) {
	rows, err := s.Queries.UserChats(ctx, queries.UserChatsParams{
		UserID: userID, After: after.After, PageSize: pageSize(after),
	})

	return pageOf(rows, err, after.Limit, chatOf)
}

func (s *Store) Access(ctx context.Context, checks []iam.Check) ([]iam.Access, error) {
	chatIDs, userIDs := make([]uuid.UUID, len(checks)), make([]uuid.UUID, len(checks))
	for i, check := range checks {
		chatIDs[i], userIDs[i] = check.ChatID, check.UserID
	}
	rows, err := s.Queries.Access(ctx, queries.AccessParams{ChatIds: chatIDs, UserIds: userIDs})
	granted := map[iam.Check]iam.Access{}
	for _, row := range rows {
		granted[iam.Check{ChatID: row.ChatID, UserID: row.UserID}] = iam.Access{
			CanRead: true, CanSend: !row.Blocked, Kind: row.Kind,
		}
	}
	answers := make([]iam.Access, len(checks))
	for i, check := range checks {
		answers[i] = granted[check]
	}

	return answers, typed(err)
}

type chatTx struct {
	tx   *queries.Queries
	chat iam.Chat
}

func (t *chatTx) Chat() iam.Chat { return t.chat }

func (t *chatTx) Update(ctx context.Context, chat iam.Chat) error {
	t.chat = chat

	return typed(t.tx.UpdateChat(ctx, queries.UpdateChatParams{
		ChatID: chat.ID, Title: chat.Title, AddPolicy: chat.AddPolicy,
	}))
}

func (t *chatTx) Member(ctx context.Context, userID uuid.UUID) (iam.Member, error) {
	row, err := t.tx.Member(ctx, queries.MemberParams{ChatID: t.chat.ID, UserID: userID})

	return memberOf(row), orMissing(err, fault.ErrMemberNotFound)
}

func (t *chatTx) Add(ctx context.Context, members []iam.Member) ([]uuid.UUID, error) {
	users, roles := make([]uuid.UUID, len(members)), make([]string, len(members))
	joined := make([]time.Time, len(members))
	for i, member := range members {
		users[i], roles[i], joined[i] = member.UserID, string(member.Role), member.JoinedAt
	}
	if err := knownUsers(ctx, t.tx, users); err != nil {
		return nil, err
	}
	added, err := t.tx.InsertMembers(ctx, queries.InsertMembersParams{
		ChatID: t.chat.ID, UserIds: users, Roles: roles, JoinedAt: joined,
	})

	return added, typed(err)
}

func (t *chatTx) SetRole(ctx context.Context, userID uuid.UUID, role iam.Role) error {
	changed, err := t.tx.SetRole(ctx, queries.SetRoleParams{
		ChatID: t.chat.ID, UserID: userID, Role: role,
	})

	return oneMember(changed, err)
}

func (t *chatTx) Remove(ctx context.Context, userID uuid.UUID) error {
	removed, err := t.tx.DeleteMember(ctx, queries.DeleteMemberParams{
		ChatID: t.chat.ID, UserID: userID,
	})

	return oneMember(removed, err)
}

func (t *chatTx) Ban(ctx context.Context, userID uuid.UUID) error {
	if err := knownUsers(ctx, t.tx, []uuid.UUID{userID}); err != nil {
		return err
	}

	return typed(t.tx.InsertBan(ctx, queries.InsertBanParams{ChatID: t.chat.ID, UserID: userID}))
}

func (t *chatTx) Unban(ctx context.Context, userID uuid.UUID) error {
	return typed(t.tx.DeleteBan(ctx, queries.DeleteBanParams{ChatID: t.chat.ID, UserID: userID}))
}

func (t *chatTx) HasAdmin(ctx context.Context) (bool, error) {
	has, err := t.tx.HasAdmin(ctx, t.chat.ID)

	return has, typed(err)
}

func (t *chatTx) Oldest(ctx context.Context) (iam.Member, error) {
	row, err := t.tx.OldestMember(ctx, t.chat.ID)

	return memberOf(row), orMissing(err, fault.ErrMemberNotFound)
}

func oneMember(changed int64, err error) error {
	if err == nil && changed == 0 {
		return fault.ErrMemberNotFound
	}

	return typed(err)
}
