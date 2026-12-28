package scylla

import (
	"context"
	"uuid"

	"github.com/gocql/gocql"

	"github.com/Manoj250/olekara/libs/go/chat"
)

// RaiseWatermark uses one statement per column, because each has its own timestamp.
func (s *Store) RaiseWatermark(ctx context.Context, mark chat.Watermark) error {
	const delivered = `UPDATE watermarks USING TIMESTAMP ? SET last_delivered_seq = ? ` +
		`WHERE chat_id = ? AND user_id = ?`
	const read = `UPDATE watermarks USING TIMESTAMP ? SET last_read_seq = ? ` +
		`WHERE chat_id = ? AND user_id = ?`
	for statement, seq := range map[string]int64{delivered: mark.Delivered, read: mark.Read} {
		if seq == 0 {
			continue
		}
		err := s.exec(ctx, statement, seq, seq, gocql.UUID(mark.ChatID), gocql.UUID(mark.UserID))
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *Store) Watermark(
	ctx context.Context, chatID, userID uuid.UUID,
) (chat.Watermark, error) {
	const statement = `SELECT last_delivered_seq, last_read_seq FROM watermarks ` +
		`WHERE chat_id = ? AND user_id = ?`
	mark := chat.Watermark{ChatID: chatID, UserID: userID}
	keys := []any{gocql.UUID(chatID), gocql.UUID(userID)}
	_, err := s.find(ctx, statement, keys, &mark.Delivered, &mark.Read)

	return mark, err
}

func (s *Store) Watermarks(
	ctx context.Context, chatID uuid.UUID, limit int,
) ([]chat.Watermark, error) {
	const statement = `SELECT user_id, last_delivered_seq, last_read_seq FROM watermarks ` +
		`WHERE chat_id = ? LIMIT ?`
	rows := s.session.Query(statement, gocql.UUID(chatID), limit).
		WithContext(ctx).Idempotent(true).Iter()
	var marks []chat.Watermark
	var userID gocql.UUID
	mark := chat.Watermark{ChatID: chatID}
	for rows.Scan(&userID, &mark.Delivered, &mark.Read) {
		mark.UserID = uuid.UUID(userID)
		marks = append(marks, mark)
	}

	return marks, typed(ctx, rows.Close())
}
