package scylla

import (
	"context"
	"slices"
	"uuid"

	"github.com/gocql/gocql"

	"github.com/Manoj250/olekara/libs/go/chat"
)

// 1000 messages of 64 KiB keep a partition under 64 MB.
const bucketSize = 1000

func bucketOf(seq int64) int64 { return (seq - 1) / bucketSize }

func (s *Store) PutMessages(ctx context.Context, messages []chat.Message) error {
	const statement = `INSERT INTO messages ` +
		`(chat_id, bucket, seq, msg_id, sender_id, payload, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`

	return each(ctx, s, messages, func(ctx context.Context, _ int, m chat.Message) error {
		return s.exec(ctx, statement, gocql.UUID(m.ChatID), bucketOf(m.Seq), m.Seq,
			gocql.UUID(m.MsgID), gocql.UUID(m.SenderID), m.Payload, m.CreatedAt)
	})
}

func (s *Store) PutIDs(ctx context.Context, messages []chat.Message) error {
	const statement = `INSERT INTO message_ids (chat_id, msg_id, seq) VALUES (?, ?, ?)`

	return each(ctx, s, messages, func(ctx context.Context, _ int, m chat.Message) error {
		return s.exec(ctx, statement, gocql.UUID(m.ChatID), gocql.UUID(m.MsgID), m.Seq)
	})
}

// After stops at the first bucket that is not full, because seq has no holes.
func (s *Store) After(
	ctx context.Context, chatID uuid.UUID, seq int64, limit int,
) ([]chat.Message, error) {
	const statement = `SELECT seq, msg_id, sender_id, payload, created_at FROM messages ` +
		`WHERE chat_id = ? AND bucket = ? AND seq > ? ORDER BY seq ASC LIMIT ?`
	found := []chat.Message{}
	for len(found) < limit {
		bucket := bucketOf(seq + 1)
		page, err := s.scan(ctx, statement, chatID, bucket, seq, limit-len(found))
		if err != nil {
			return nil, err
		}
		found = append(found, page...)
		if len(page) > 0 {
			seq = page[len(page)-1].Seq
		}
		if bucketOf(seq+1) == bucket {
			break
		}
	}

	return found, nil
}

// Before starts at the head at most, so a made-up cursor cannot walk endless empty buckets.
func (s *Store) Before(
	ctx context.Context, chatID uuid.UUID, seq int64, limit int,
) ([]chat.Message, error) {
	const statement = `SELECT seq, msg_id, sender_id, payload, created_at FROM messages ` +
		`WHERE chat_id = ? AND bucket = ? AND seq < ? ORDER BY seq DESC LIMIT ?`
	heads, err := s.Heads(ctx, []uuid.UUID{chatID})
	if err != nil {
		return nil, err
	}
	seq = min(seq, heads[chatID]+1)
	found := []chat.Message{}
	for len(found) < limit && seq > 1 {
		bucket := bucketOf(seq - 1)
		page, err := s.scan(ctx, statement, chatID, bucket, seq, limit-len(found))
		if err != nil {
			return nil, err
		}
		found = append(found, page...)
		seq = bucket*bucketSize + 1
	}
	slices.Reverse(found)

	return found, nil
}

func (s *Store) scan(
	ctx context.Context, statement string, chatID uuid.UUID, bucket, seq int64, limit int,
) ([]chat.Message, error) {
	rows := s.session.Query(statement, gocql.UUID(chatID), bucket, seq, limit).
		WithContext(ctx).Idempotent(true).Iter()
	var found []chat.Message
	var msgID, senderID gocql.UUID
	message := chat.Message{ChatID: chatID}
	for rows.Scan(&message.Seq, &msgID, &senderID, &message.Payload, &message.CreatedAt) {
		message.MsgID, message.SenderID = uuid.UUID(msgID), uuid.UUID(senderID)
		found = append(found, message)
		message.Payload = nil // Scan would reuse the array.
	}

	return found, typed(ctx, rows.Close())
}
