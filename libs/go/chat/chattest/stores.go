// Package chattest holds the contract every chat store must pass, in-memory or real.
package chattest

import (
	"reflect"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/chat"
)

func NewMessage(chatID uuid.UUID, seq int64) chat.Message {
	return chat.Message{
		ChatID: chatID, MsgID: uuid.NewV7(), SenderID: uuid.NewV7(), Seq: seq,
		Payload: []byte("hello"), CreatedAt: time.UnixMilli(seq).UTC(),
	}
}

func Seqs(messages []chat.Message) []int64 {
	seqs := make([]int64, len(messages))
	for i, message := range messages {
		seqs[i] = message.Seq
	}

	return seqs
}

func RunMessageStore(t *testing.T, store chat.MessageStore) {
	t.Helper()
	t.Run("unknown chats and ids are absent", func(t *testing.T) {
		t.Parallel()
		chatID := uuid.NewV7()
		heads, err := store.Heads(t.Context(), []uuid.UUID{chatID})
		must(t, err)
		seqs, err := store.FindSeqs(t.Context(), chatID, []uuid.UUID{uuid.NewV7()})
		must(t, err)
		if len(heads) != 0 || len(seqs) != 0 {
			t.Errorf("heads = %v, seqs = %v, want none", heads, seqs)
		}
	})
	t.Run("a head never goes down", func(t *testing.T) {
		t.Parallel()
		chatID := uuid.NewV7()
		must(t, store.RaiseHead(t.Context(), chatID, 7))
		must(t, store.RaiseHead(t.Context(), chatID, 3))
		heads, err := store.Heads(t.Context(), []uuid.UUID{chatID})
		must(t, err)
		if heads[chatID] != 7 {
			t.Errorf("head = %d, want 7", heads[chatID])
		}
	})
	t.Run("ids map to the seq they were given", func(t *testing.T) {
		t.Parallel()
		message := NewMessage(uuid.NewV7(), 4)
		must(t, store.PutIDs(t.Context(), []chat.Message{message}))
		seqs, err := store.FindSeqs(t.Context(), message.ChatID, []uuid.UUID{message.MsgID})
		must(t, err)
		if seqs[message.MsgID] != 4 {
			t.Errorf("seq = %d, want 4", seqs[message.MsgID])
		}
	})
	t.Run("a second insert silently overwrites", func(t *testing.T) {
		t.Parallel()
		first := NewMessage(uuid.NewV7(), 1)
		second := NewMessage(first.ChatID, 1)
		must(t, store.PutMessages(t.Context(), []chat.Message{first}))
		must(t, store.PutMessages(t.Context(), []chat.Message{second}))
		got, err := store.After(t.Context(), first.ChatID, 0, 10)
		must(t, err)
		if len(got) != 1 || got[0].MsgID != second.MsgID {
			t.Errorf("got %v, want only the second message", got)
		}
	})
	t.Run("ranges are exclusive, ascending and cross buckets", func(t *testing.T) {
		t.Parallel()
		chatID := uuid.NewV7()
		var messages []chat.Message
		for seq := int64(998); seq <= 1003; seq++ {
			messages = append(messages, NewMessage(chatID, seq))
		}
		must(t, store.PutMessages(t.Context(), messages))
		must(t, store.RaiseHead(t.Context(), chatID, 1003))

		after, err := store.After(t.Context(), chatID, 999, 3)
		must(t, err)
		before, err := store.Before(t.Context(), chatID, 1002, 3)
		must(t, err)
		if got := Seqs(after); !slices.Equal(got, []int64{1000, 1001, 1002}) {
			t.Errorf("After = %v", got)
		}
		if got := Seqs(before); !slices.Equal(got, []int64{999, 1000, 1001}) {
			t.Errorf("Before = %v", got)
		}
	})
	t.Run("a cursor far past the end finds the newest", func(t *testing.T) {
		t.Parallel()
		message := NewMessage(uuid.NewV7(), 1)
		must(t, store.PutMessages(t.Context(), []chat.Message{message}))
		must(t, store.RaiseHead(t.Context(), message.ChatID, 1))
		before, err := store.Before(t.Context(), message.ChatID, 1<<62, 3)
		must(t, err)
		after, err := store.After(t.Context(), message.ChatID, 1<<62, 3)
		must(t, err)
		if len(before) != 1 || len(after) != 0 {
			t.Errorf("Before = %v, After = %v", Seqs(before), Seqs(after))
		}
	})
	t.Run("a message comes back as it was saved", func(t *testing.T) {
		t.Parallel()
		saved := NewMessage(uuid.NewV7(), 1)
		must(t, store.PutMessages(t.Context(), []chat.Message{saved}))
		got, err := store.After(t.Context(), saved.ChatID, 0, 1)
		must(t, err)
		if len(got) != 1 || !reflect.DeepEqual(got[0], saved) {
			t.Errorf("got %+v, want %+v", got, saved)
		}
	})
}

func RunWatermarkStore(t *testing.T, store chat.WatermarkStore) {
	t.Helper()
	t.Run("each column only moves up", func(t *testing.T) {
		t.Parallel()
		chatID, userID := uuid.NewV7(), uuid.NewV7()
		for _, mark := range []chat.Watermark{{Delivered: 9, Read: 5}, {Delivered: 6, Read: 8}} {
			mark.ChatID, mark.UserID = chatID, userID
			must(t, store.RaiseWatermark(t.Context(), mark))
		}
		got, err := store.Watermark(t.Context(), chatID, userID)
		must(t, err)
		if got.Delivered != 9 || got.Read != 8 {
			t.Errorf("got %+v, want delivered 9 and read 8", got)
		}
	})
	t.Run("a user with no receipts is at zero", func(t *testing.T) {
		t.Parallel()
		got, err := store.Watermark(t.Context(), uuid.NewV7(), uuid.NewV7())
		must(t, err)
		if got.Delivered != 0 || got.Read != 0 {
			t.Errorf("got %+v, want zeroes", got)
		}
	})
	t.Run("a listing is capped", func(t *testing.T) {
		t.Parallel()
		chatID := uuid.NewV7()
		for range 3 {
			mark := chat.Watermark{ChatID: chatID, UserID: uuid.NewV7(), Read: 1}
			must(t, store.RaiseWatermark(t.Context(), mark))
		}
		got, err := store.Watermarks(t.Context(), chatID, 2)
		must(t, err)
		if len(got) != 2 {
			t.Errorf("got %d, want 2", len(got))
		}
	})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
