package iam

import (
	"context"
	"time"
	"uuid"
)

type (
	Kind   string
	Role   string
	Policy string
)

const (
	KindDirect    Kind = "direct"
	KindGroup     Kind = "group"
	KindBroadcast Kind = "broadcast"

	RoleAdmin  Role = "admin"
	RoleMember Role = "member"

	PolicyAdmins  Policy = "admins"
	PolicyMembers Policy = "members"
)

type User struct {
	ID           uuid.UUID
	Username     string
	PasswordHash string
}

type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	DeviceID   uuid.UUID
	DeviceName string
	TokenHash  [32]byte
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

type Chat struct {
	ID        uuid.UUID
	Kind      Kind
	Title     string
	AddPolicy Policy
	CreatorID uuid.UUID
	CreatedAt time.Time
}

type Member struct {
	UserID   uuid.UUID
	Role     Role
	JoinedAt time.Time
}

type Check struct{ ChatID, UserID uuid.UUID }

// Access is all zero both for an unknown chat and for one the user is not in.
type Access struct {
	CanRead bool
	CanSend bool
	Kind    Kind
}

// Page asks for up to Limit rows after a cursor; answers also say whether more follow.
type Page struct {
	After uuid.UUID
	Limit int
}

type Store interface {
	UserStore
	SessionStore
	ChatStore
	BlockStore
}

type UserStore interface {
	CreateUser(ctx context.Context, user User) error
	UserByName(ctx context.Context, username string) (User, error)
	// CountLogin returns the attempts in this window, including this one.
	CountLogin(ctx context.Context, username string, window time.Time) (int, error)
	// ForgetLogins returns how many it deleted, which is at most limit.
	ForgetLogins(ctx context.Context, before time.Time, limit int) (int, error)
}

type SessionStore interface {
	// PutSession returns the session it replaced on the same device, or nil.
	PutSession(ctx context.Context, session Session) (*Session, error)
	SessionByToken(ctx context.Context, tokenHash [32]byte) (Session, error)
	Sessions(ctx context.Context, userID uuid.UUID, now time.Time) ([]Session, error)
	LiveSessions(ctx context.Context, ids []uuid.UUID, now time.Time) ([]uuid.UUID, error)
	DeleteSession(ctx context.Context, userID, sessionID uuid.UUID) error
	DeleteSessions(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// DeleteExpired returns how many it deleted, which is at most limit.
	DeleteExpired(ctx context.Context, now time.Time, limit int) (int, error)
}

type ChatStore interface {
	// CreateChat returns the existing chat, and false, when that direct chat already exists.
	CreateChat(ctx context.Context, chat Chat, members []Member) (Chat, bool, error)
	// ChangeChat locks the chat: change sees and makes one consistent update, or none.
	ChangeChat(ctx context.Context, chatID uuid.UUID, change func(ChatTx) error) error
	Chat(ctx context.Context, chatID, userID uuid.UUID) (Chat, error)
	// Broadcast finds a chat of that kind, which needs no membership.
	Broadcast(ctx context.Context, chatID uuid.UUID) (Chat, error)
	DirectChat(ctx context.Context, userID, otherID uuid.UUID) (Chat, error)
	Members(ctx context.Context, chatID uuid.UUID, page Page) ([]Member, bool, error)
	UserChats(ctx context.Context, userID uuid.UUID, page Page) ([]Chat, bool, error)
	Access(ctx context.Context, checks []Check) ([]Access, error)
}

type BlockStore interface {
	Block(ctx context.Context, userID, otherID uuid.UUID) error
	Unblock(ctx context.Context, userID, otherID uuid.UUID) error
	Blocks(ctx context.Context, userID uuid.UUID, page Page) ([]uuid.UUID, bool, error)
}

type ChatTx interface {
	Chat() Chat
	Update(ctx context.Context, chat Chat) error
	Member(ctx context.Context, userID uuid.UUID) (Member, error)
	// Add returns only the people who were not in the chat yet.
	Add(ctx context.Context, members []Member) ([]uuid.UUID, error)
	SetRole(ctx context.Context, userID uuid.UUID, role Role) error
	Remove(ctx context.Context, userID uuid.UUID) error
	Ban(ctx context.Context, userID uuid.UUID) error
	Unban(ctx context.Context, userID uuid.UUID) error
	HasAdmin(ctx context.Context) (bool, error)
	// Oldest returns the longest-standing member, or ErrMemberNotFound in an empty chat.
	Oldest(ctx context.Context) (Member, error)
}
