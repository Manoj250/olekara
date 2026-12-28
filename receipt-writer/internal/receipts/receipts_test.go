package receipts_test

import (
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"uuid"

	"google.golang.org/protobuf/proto"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/receipt-writer/internal/receipts"
)

const (
	delivered = events.ReceiptKind_RECEIPT_KIND_DELIVERED
	read      = events.ReceiptKind_RECEIPT_KIND_READ
)

type world struct {
	t       *testing.T
	store   *scylla.Memory
	broker  *kafka.Memory
	redis   *redis.Memory
	service *receipts.Service
	iam     *iamclient.Memory
	chatID  uuid.UUID
	userID  uuid.UUID
	live    <-chan []byte
}

func newWorld(t *testing.T, head int64) *world {
	t.Helper()

	return newGroup(t, 2, head)
}

func newGroup(t *testing.T, members int, head int64) *world {
	t.Helper()
	w := &world{
		t: t, store: scylla.NewMemory(), broker: kafka.NewMemory(4), redis: redis.NewMemory(),
		iam: iamclient.NewMemory(), userID: uuid.NewV7(),
	}
	users := make([]uuid.UUID, members)
	for i := range users {
		users[i] = uuid.NewV7()
	}
	w.chatID = w.iam.AddChat(commonapi.Group, users...)
	w.live = w.redis.Subscribe(fanout.ChatChannel(w.chatID))
	w.service = receipts.New(
		receipts.Config{PollLimit: 100, Parallelism: 4, TickMembers: 50},
		receipts.Deps{
			Bus: w.broker.Join(bus.TopicReceipts, "receipt-writer"), Watermarks: w.store,
			Messages: w.store, Fanout: w.redis, Members: w.iam, Log: slog.New(slog.DiscardHandler),
		},
	)
	w.saved(head)

	return w
}

func (w *world) saved(head int64) {
	w.t.Helper()
	if err := w.store.RaiseHead(w.t.Context(), w.chatID, head); err != nil {
		w.t.Error(err)
	}
}

func (w *world) receipt(kind events.ReceiptKind, seq int64) {
	w.t.Helper()
	w.produce(chat.Marshal(&events.Receipt{
		ChatId: w.chatID.String(), UserId: w.userID.String(), Kind: kind, Seq: seq,
	}))
}

func (w *world) produce(value []byte) {
	w.t.Helper()
	err := w.broker.Produce(w.t.Context(), bus.TopicReceipts, w.chatID.String(), value)
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) step() {
	w.t.Helper()
	if err := w.service.Step(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) wantMark(wantDelivered, wantRead int64) {
	w.t.Helper()
	mark, err := w.store.Watermark(w.t.Context(), w.chatID, w.userID)
	if err != nil || mark.Delivered != wantDelivered || mark.Read != wantRead {
		w.t.Errorf("mark = %+v, err = %v, want %d and %d", mark, err, wantDelivered, wantRead)
	}
}

func TestManyReceiptsBecomeOneUpdatePerKind(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 9)
	for seq := range int64(9) {
		w.receipt(delivered, seq+1)
	}
	w.receipt(read, 4)
	w.step()

	w.wantMark(9, 4)
	got := map[events.ReceiptKind]int64{}
	for range 2 {
		var event events.ChatEvent
		if err := proto.Unmarshal(<-w.live, &event); err != nil {
			t.Fatal(err)
		}
		got[event.GetWatermark().GetKind()] = event.GetWatermark().GetSeq()
	}
	if got[delivered] != 9 || got[read] != 4 || len(w.live) != 0 {
		t.Errorf("published %v and %d more, want delivered 9 and read 4", got, len(w.live))
	}
}

func TestReadingImpliesDelivery(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 5)
	w.receipt(read, 5)
	w.step()

	w.wantMark(5, 5)
}

func TestALateReceiptChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 5)
	w.receipt(read, 5)
	w.step()
	w.receipt(delivered, 2)
	w.step()

	w.wantMark(5, 5)
}

func TestAForgedReceiptStopsAtTheHead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 5)
		w.receipt(read, 1<<62)
		w.step()

		w.wantMark(5, 5)
	})
}

func TestAReceiptWaitsForItsMessageToBeSaved(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t, 5)
		w.receipt(delivered, 6)
		done := make(chan struct{})
		go func() {
			defer close(done)
			w.step()
		}()
		synctest.Wait()
		w.saved(6)
		<-done

		w.wantMark(6, 0)
	})
}

func TestBigGroupsKeepWatermarksButPublishNoTicks(t *testing.T) {
	t.Parallel()
	w := newGroup(t, 51, 5)
	w.receipt(read, 5)
	w.step()

	w.wantMark(5, 5)
	if len(w.live) != 0 {
		t.Errorf("published %d ticks, want none", len(w.live))
	}
}

func TestSkipsUnreadableReceipts(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 5)
	w.produce([]byte("not protobuf"))
	w.receipt(events.ReceiptKind_RECEIPT_KIND_UNSPECIFIED, 3)
	w.receipt(delivered, 2)
	w.step()

	w.wantMark(2, 0)
}

func TestAStoreFailureLeavesTheReceiptQueued(t *testing.T) {
	t.Parallel()
	w := newWorld(t, 5)
	w.receipt(read, 5)
	w.store.Fail("RaiseWatermark", fault.ErrInternal)

	if err := w.service.Step(t.Context()); !errors.Is(err, fault.ErrInternal) {
		t.Errorf("err = %v, want the store's", err)
	}
	w.wantMark(0, 0)
}
