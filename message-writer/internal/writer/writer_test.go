package writer_test

import (
	"errors"
	"log/slog"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"uuid"

	"google.golang.org/protobuf/proto"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/chattest"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/message-writer/internal/writer"
)

type world struct {
	t      *testing.T
	store  *scylla.Memory
	broker *kafka.Memory
	redis  *redis.Memory
	member *kafka.Member
	iam    *iamclient.Memory
	// notified is iam, unless the test is about a broadcast.
	notified chat.Members
}

func newWorld(t *testing.T) *world {
	t.Helper()

	iam := iamclient.NewMemory()

	return &world{
		t: t, store: scylla.NewMemory(), broker: kafka.NewMemory(4), redis: redis.NewMemory(),
		iam: iam, notified: iam,
	}
}

// step runs one poll on a fresh process, as after a restart.
func (w *world) step() error {
	w.t.Helper()
	if w.member != nil {
		w.member.Leave()
	}
	w.member = w.broker.Join(bus.TopicMessages, "message-writer")
	config := writer.Config{PollLimit: 100, Parallelism: 4, MemberPage: 2}
	service := writer.New(config, writer.Deps{
		Bus: w.member, Store: w.store, Fanout: w.redis, Members: w.notified,
		Log: slog.New(slog.DiscardHandler),
	})

	return service.Step(w.t.Context())
}

func (w *world) send(chatID, msgID uuid.UUID, payload string) {
	w.t.Helper()
	w.produce(chatID, chat.Message{
		MsgID: msgID, ChatID: chatID, SenderID: uuid.NewV7(), Payload: []byte(payload),
	}.Encode())
}

func (w *world) produce(chatID uuid.UUID, value []byte) {
	w.t.Helper()
	err := w.broker.Produce(w.t.Context(), bus.TopicMessages, chatID.String(), value)
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) history(chatID uuid.UUID) []chat.Message {
	w.t.Helper()
	messages, err := w.store.After(w.t.Context(), chatID, 0, 100)
	if err != nil {
		w.t.Fatal(err)
	}

	return messages
}

func payloads(messages []chat.Message) string {
	var joined []byte
	for _, message := range messages {
		joined = append(joined, message.Payload...)
	}

	return string(joined)
}

func TestNumbersEachChatFromOneWithoutGaps(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	first, second := uuid.NewV7(), uuid.NewV7()
	w.send(first, uuid.NewV7(), "a")
	w.send(second, uuid.NewV7(), "x")
	w.send(first, uuid.NewV7(), "b")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}
	w.send(first, uuid.NewV7(), "c")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}

	if got := w.history(first); payloads(got) != "abc" ||
		!slices.Equal(chattest.Seqs(got), []int64{1, 2, 3}) {
		t.Errorf("first chat = %v", got)
	}
	if got := w.history(second); payloads(got) != "x" || got[0].Seq != 1 {
		t.Errorf("second chat = %v", got)
	}
}

func TestStoresARetriedMessageOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	chatID, msgID := uuid.NewV7(), uuid.NewV7()
	w.send(chatID, msgID, "a")
	w.send(chatID, msgID, "a")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}
	w.send(chatID, msgID, "a")
	w.send(chatID, uuid.NewV7(), "b")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}

	if got := w.history(chatID); payloads(got) != "ab" || got[1].Seq != 2 {
		t.Errorf("history = %v, want a and b at 1 and 2", got)
	}
}

func TestAReusedIDCannotReplaceAMessage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	chatID, msgID := uuid.NewV7(), uuid.NewV7()
	w.send(chatID, msgID, "original")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}
	w.send(chatID, msgID, "forged")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}

	if got := payloads(w.history(chatID)); got != "original" {
		t.Errorf("history = %q, want the original only", got)
	}
}

func TestACrashAtAnyStepLosesAndRepeatsNothing(t *testing.T) {
	t.Parallel()
	crash := fault.ErrInternal
	for _, operation := range []string{"Heads", "FindSeqs", "PutMessages", "PutIDs", "RaiseHead"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			chatID := uuid.NewV7()
			live := w.redis.Subscribe(fanout.ChatChannel(chatID))
			for _, payload := range []string{"a", "b", "c"} {
				w.send(chatID, uuid.NewV7(), payload)
			}
			w.store.Fail(operation, crash)
			if err := w.step(); !errors.Is(err, crash) {
				t.Fatalf("err = %v, want the crash", err)
			}
			w.send(chatID, uuid.NewV7(), "d")
			if err := w.step(); err != nil {
				t.Fatal(err)
			}

			got := w.history(chatID)
			if payloads(got) != "abcd" || !slices.Equal(chattest.Seqs(got), []int64{1, 2, 3, 4}) {
				t.Errorf("history = %v", got)
			}
			assertLiveMatches(t, live, got)
		})
	}
}

// assertLiveMatches proves a repeated publish carried the same seq as the first.
func assertLiveMatches(t *testing.T, live <-chan []byte, stored []chat.Message) {
	t.Helper()
	want, got := map[string]int64{}, map[string]int64{}
	for _, message := range stored {
		want[message.MsgID.String()] = message.Seq
	}
	for len(live) > 0 {
		message := decodeMessage(t, <-live)
		if seq, seen := got[message.GetMsgId()]; seen && seq != message.GetSeq() {
			t.Errorf("message went out as %d and %d", seq, message.GetSeq())
		}
		got[message.GetMsgId()] = message.GetSeq()
	}
	if !maps.Equal(got, want) {
		t.Errorf("live = %v, stored = %v", got, want)
	}
}

func decodeMessage(t *testing.T, value []byte) *events.Message {
	t.Helper()
	var event events.ChatEvent
	if err := proto.Unmarshal(value, &event); err != nil {
		t.Fatal(err)
	}

	return event.GetMessage()
}

func TestRetriesASlowStore(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		chatID := uuid.NewV7()
		w.send(chatID, uuid.NewV7(), "a")
		w.store.Fail("PutMessages", fault.ErrStoreTimeout, fault.ErrStoreTimeout)

		if err := w.step(); err != nil || payloads(w.history(chatID)) != "a" {
			t.Errorf("err = %v, history = %v", err, w.history(chatID))
		}
	})
}

func TestNotifiesEveryMemberWithoutTheMessage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	members := []uuid.UUID{uuid.NewV7(), uuid.NewV7(), uuid.NewV7()}
	chatID := w.iam.AddChat(commonapi.Group, members...)
	inboxes := make([]<-chan []byte, 0, len(members))
	for _, member := range members {
		inboxes = append(inboxes, w.redis.Subscribe(fanout.NotifyChannel(member)))
	}
	w.send(chatID, uuid.NewV7(), "secret")
	if err := w.step(); err != nil {
		t.Fatal(err)
	}

	for i, inbox := range inboxes {
		if len(inbox) != 1 {
			t.Fatalf("member %d got %d notifies, want 1", i, len(inbox))
		}
		var notify events.Notify
		if err := proto.Unmarshal(<-inbox, &notify); err != nil || notify.GetSeq() != 1 ||
			notify.GetChatId() != chatID.String() {
			t.Errorf("notify = %v, err = %v", &notify, err)
		}
	}
}

func TestABroadcastIsLiveAndSavedButNotifiesNobody(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.notified = writer.Nobody{}
	member := uuid.NewV7()
	chatID := w.iam.AddChat(commonapi.Broadcast, member)
	live := w.redis.Subscribe(fanout.ChatChannel(chatID))
	pings := w.redis.Subscribe(fanout.NotifyChannel(member))
	w.send(chatID, uuid.NewV7(), "a")

	if err := w.step(); err != nil || payloads(w.history(chatID)) != "a" {
		t.Errorf("err = %v, history = %v", err, w.history(chatID))
	}
	if len(live) != 1 || len(pings) != 0 {
		t.Errorf("published %d and notified %d, want 1 and 0", len(live), len(pings))
	}
}

func TestSavesEvenWhenLiveDeliveryFails(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		chatID := uuid.NewV7()
		w.send(chatID, uuid.NewV7(), "a")
		for range 50 {
			w.redis.Fail("Publish", fault.ErrFanoutUnavailable)
		}

		if err := w.step(); err != nil || payloads(w.history(chatID)) != "a" {
			t.Errorf("err = %v, history = %v", err, w.history(chatID))
		}
	})
}

func TestSkipsAnUnreadableRecord(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	chatID := uuid.NewV7()
	w.produce(chatID, []byte("not protobuf"))
	w.send(chatID, uuid.NewV7(), "a")

	if err := w.step(); err != nil || payloads(w.history(chatID)) != "a" {
		t.Errorf("err = %v, history = %v", err, w.history(chatID))
	}
}
