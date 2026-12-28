// Package postgres follows https://www.postgresql.org/docs/18/transaction-iso.html
package postgres

import (
	"context"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/faults"
)

type pair struct{ first, second uuid.UUID }

type attempts struct {
	window time.Time
	count  int
}

type chatRow struct {
	chat    iam.Chat
	members map[uuid.UUID]iam.Member
	banned  map[uuid.UUID]bool
}

type Memory struct {
	faults.Guard

	users    map[string]iam.User
	userIDs  map[uuid.UUID]bool
	logins   map[string]attempts
	sessions map[uuid.UUID]iam.Session
	chats    map[uuid.UUID]chatRow
	directs  map[pair]uuid.UUID
	blocks   map[pair]bool
}

func NewMemory() *Memory {
	return &Memory{
		users:    map[string]iam.User{},
		userIDs:  map[uuid.UUID]bool{},
		logins:   map[string]attempts{},
		sessions: map[uuid.UUID]iam.Session{},
		chats:    map[uuid.UUID]chatRow{},
		directs:  map[pair]uuid.UUID{},
		blocks:   map[pair]bool{},
	}
}

func (m *Memory) CreateUser(ctx context.Context, user iam.User) error {
	return m.Run(ctx, "CreateUser", func() error {
		if _, taken := m.users[user.Username]; taken {
			return fault.ErrUsernameTaken
		}
		m.users[user.Username] = user
		m.userIDs[user.ID] = true

		return nil
	})
}

func (m *Memory) UserByName(ctx context.Context, username string) (iam.User, error) {
	return query(ctx, m, "UserByName", func() (iam.User, error) {
		return found(m.users, username, fault.ErrUserNotFound)
	})
}

func (m *Memory) CountLogin(
	ctx context.Context, username string, window time.Time,
) (int, error) {
	return query(ctx, m, "CountLogin", func() (int, error) {
		current := m.logins[username]
		if !current.window.Equal(window) {
			current = attempts{window: window}
		}
		current.count++
		m.logins[username] = current

		return current.count, nil
	})
}

func (m *Memory) ForgetLogins(ctx context.Context, before time.Time, limit int) (int, error) {
	return query(ctx, m, "ForgetLogins", func() (int, error) {
		return deleteUpTo(limit, m.logins, func(tries attempts) bool {
			return tries.window.Before(before)
		}), nil
	})
}

func (m *Memory) PutSession(ctx context.Context, session iam.Session) (*iam.Session, error) {
	return query(ctx, m, "PutSession", func() (*iam.Session, error) {
		var replaced *iam.Session
		for id, other := range m.sessions {
			if other.UserID == session.UserID && other.DeviceID == session.DeviceID {
				replaced = &other
				delete(m.sessions, id)
			}
		}
		m.sessions[session.ID] = session

		return replaced, nil
	})
}

func (m *Memory) SessionByToken(ctx context.Context, tokenHash [32]byte) (iam.Session, error) {
	return query(ctx, m, "SessionByToken", func() (iam.Session, error) {
		for _, session := range m.sessions {
			if session.TokenHash == tokenHash {
				return session, nil
			}
		}

		return iam.Session{}, fault.ErrTokenInvalid
	})
}

func (m *Memory) Sessions(
	ctx context.Context, userID uuid.UUID, now time.Time,
) ([]iam.Session, error) {
	return query(ctx, m, "Sessions", func() ([]iam.Session, error) {
		var live []iam.Session
		for _, id := range sortedIDs(m.sessions) {
			if session := m.sessions[id]; session.UserID == userID && now.Before(session.ExpiresAt) {
				live = append(live, session)
			}
		}

		return live, nil
	})
}

func (m *Memory) LiveSessions(
	ctx context.Context, ids []uuid.UUID, now time.Time,
) ([]uuid.UUID, error) {
	return query(ctx, m, "LiveSessions", func() ([]uuid.UUID, error) {
		var live []uuid.UUID
		for _, id := range ids {
			if now.Before(m.sessions[id].ExpiresAt) {
				live = append(live, id)
			}
		}

		return live, nil
	})
}

func (m *Memory) DeleteSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	return m.Run(ctx, "DeleteSession", func() error {
		if m.sessions[sessionID].UserID != userID {
			return fault.ErrSessionNotFound
		}
		delete(m.sessions, sessionID)

		return nil
	})
}

func (m *Memory) DeleteSessions(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	return query(ctx, m, "DeleteSessions", func() ([]uuid.UUID, error) {
		var deleted []uuid.UUID
		for _, id := range sortedIDs(m.sessions) {
			if m.sessions[id].UserID == userID {
				deleted = append(deleted, id)
				delete(m.sessions, id)
			}
		}

		return deleted, nil
	})
}

func (m *Memory) DeleteExpired(ctx context.Context, now time.Time, limit int) (int, error) {
	return query(ctx, m, "DeleteExpired", func() (int, error) {
		return deleteUpTo(limit, m.sessions, func(session iam.Session) bool {
			return !now.Before(session.ExpiresAt)
		}), nil
	})
}

func (m *Memory) Block(ctx context.Context, userID, otherID uuid.UUID) error {
	return m.Run(ctx, "Block", func() error {
		if !m.userIDs[otherID] {
			return fault.ErrUserNotFound
		}
		m.blocks[pair{userID, otherID}] = true

		return nil
	})
}

func (m *Memory) Unblock(ctx context.Context, userID, otherID uuid.UUID) error {
	return m.Run(ctx, "Unblock", func() error {
		delete(m.blocks, pair{userID, otherID})

		return nil
	})
}

func (m *Memory) Blocks(
	ctx context.Context, userID uuid.UUID, page iam.Page,
) ([]uuid.UUID, bool, error) {
	blocked := map[uuid.UUID]uuid.UUID{}

	return paged(ctx, m, "Blocks", page, func() map[uuid.UUID]uuid.UUID {
		for block := range m.blocks {
			if block.first == userID {
				blocked[block.second] = block.second
			}
		}

		return blocked
	})
}

func query[T any](
	ctx context.Context, m *Memory, operation string, body func() (T, error),
) (T, error) {
	var result T
	err := m.Run(ctx, operation, func() error {
		var err error
		result, err = body()

		return err
	})

	return result, err
}

func paged[T any](
	ctx context.Context, m *Memory, operation string, page iam.Page,
	rows func() map[uuid.UUID]T,
) ([]T, bool, error) {
	more := false
	found, err := query(ctx, m, operation, func() ([]T, error) {
		var found []T
		all := rows()
		for _, id := range sortedIDs(all) {
			if id.Compare(page.After) <= 0 {
				continue
			}
			if len(found) == page.Limit {
				more = true

				break
			}
			found = append(found, all[id])
		}

		return found, nil
	})

	return found, more, err
}

func found[K comparable, V any](rows map[K]V, key K, missing error) (V, error) {
	row, ok := rows[key]
	if !ok {
		return row, missing
	}

	return row, nil
}

func deleteUpTo[K comparable, V any](limit int, rows map[K]V, stale func(V) bool) int {
	deleted := 0
	for key, row := range rows {
		if deleted < limit && stale(row) {
			delete(rows, key)
			deleted++
		}
	}

	return deleted
}

func sortedIDs[V any](rows map[uuid.UUID]V) []uuid.UUID {
	return slices.SortedFunc(maps.Keys(rows), uuid.UUID.Compare)
}
