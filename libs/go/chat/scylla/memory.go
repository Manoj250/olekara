// Package scylla follows https://docs.scylladb.com/manual/branch-2026.1/cql/dml/insert.html
package scylla

import (
	"context"
	"maps"
	"slices"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/faults"
)

type idKey struct{ chatID, msgID uuid.UUID }

type Memory struct {
	faults.Guard

	messages   map[uuid.UUID]map[int64]chat.Message
	ids        map[idKey]int64
	heads      map[uuid.UUID]int64
	watermarks map[uuid.UUID]map[uuid.UUID]chat.Watermark
}

func NewMemory() *Memory {
	return &Memory{
		messages:   map[uuid.UUID]map[int64]chat.Message{},
		ids:        map[idKey]int64{},
		heads:      map[uuid.UUID]int64{},
		watermarks: map[uuid.UUID]map[uuid.UUID]chat.Watermark{},
	}
}

func (m *Memory) Heads(ctx context.Context, chatIDs []uuid.UUID) (map[uuid.UUID]int64, error) {
	found := map[uuid.UUID]int64{}
	err := m.Run(ctx, "Heads", func() error {
		for _, chatID := range chatIDs {
			if head, ok := m.heads[chatID]; ok {
				found[chatID] = head
			}
		}

		return nil
	})

	return found, err
}

func (m *Memory) FindSeqs(
	ctx context.Context, chatID uuid.UUID, msgIDs []uuid.UUID,
) (map[uuid.UUID]int64, error) {
	found := map[uuid.UUID]int64{}
	err := m.Run(ctx, "FindSeqs", func() error {
		for _, msgID := range msgIDs {
			if seq, ok := m.ids[idKey{chatID, msgID}]; ok {
				found[msgID] = seq
			}
		}

		return nil
	})

	return found, err
}

func (m *Memory) PutMessages(ctx context.Context, messages []chat.Message) error {
	return m.Run(ctx, "PutMessages", func() error {
		for _, message := range messages {
			if m.messages[message.ChatID] == nil {
				m.messages[message.ChatID] = map[int64]chat.Message{}
			}
			m.messages[message.ChatID][message.Seq] = message
		}

		return nil
	})
}

func (m *Memory) PutIDs(ctx context.Context, messages []chat.Message) error {
	return m.Run(ctx, "PutIDs", func() error {
		for _, message := range messages {
			m.ids[idKey{message.ChatID, message.MsgID}] = message.Seq
		}

		return nil
	})
}

func (m *Memory) RaiseHead(ctx context.Context, chatID uuid.UUID, seq int64) error {
	return m.Run(ctx, "RaiseHead", func() error {
		m.heads[chatID] = max(m.heads[chatID], seq)

		return nil
	})
}

func (m *Memory) After(
	ctx context.Context, chatID uuid.UUID, seq int64, limit int,
) ([]chat.Message, error) {
	found, err := m.scan(ctx, "After", chatID, func(candidate int64) bool { return candidate > seq })

	return found[:min(limit, len(found))], err
}

func (m *Memory) Before(
	ctx context.Context, chatID uuid.UUID, seq int64, limit int,
) ([]chat.Message, error) {
	found, err := m.scan(ctx, "Before", chatID, func(candidate int64) bool { return candidate < seq })

	return found[max(0, len(found)-limit):], err
}

func (m *Memory) RaiseWatermark(ctx context.Context, mark chat.Watermark) error {
	return m.Run(ctx, "RaiseWatermark", func() error {
		if m.watermarks[mark.ChatID] == nil {
			m.watermarks[mark.ChatID] = map[uuid.UUID]chat.Watermark{}
		}
		m.watermarks[mark.ChatID][mark.UserID] = mark.Raise(m.watermarks[mark.ChatID][mark.UserID])

		return nil
	})
}

func (m *Memory) Watermark(
	ctx context.Context, chatID, userID uuid.UUID,
) (chat.Watermark, error) {
	mark := chat.Watermark{ChatID: chatID, UserID: userID}
	err := m.Run(ctx, "Watermark", func() error {
		if stored, ok := m.watermarks[chatID][userID]; ok {
			mark = stored
		}

		return nil
	})

	return mark, err
}

func (m *Memory) Watermarks(
	ctx context.Context, chatID uuid.UUID, limit int,
) ([]chat.Watermark, error) {
	var marks []chat.Watermark
	err := m.Run(ctx, "Watermarks", func() error {
		marks = slices.SortedFunc(maps.Values(m.watermarks[chatID]), func(a, b chat.Watermark) int {
			return a.UserID.Compare(b.UserID)
		})

		return nil
	})

	return marks[:min(limit, len(marks))], err
}

func (m *Memory) scan(
	ctx context.Context, operation string, chatID uuid.UUID, matches func(int64) bool,
) ([]chat.Message, error) {
	found := []chat.Message{}
	err := m.Run(ctx, operation, func() error {
		for _, seq := range slices.Sorted(maps.Keys(m.messages[chatID])) {
			if matches(seq) {
				found = append(found, m.messages[chatID][seq])
			}
		}

		return nil
	})

	return found, err
}
