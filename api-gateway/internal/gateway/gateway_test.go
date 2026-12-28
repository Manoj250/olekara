package gateway_test

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/api-gateway/internal/gateway"
	"github.com/Manoj250/olekara/api-gateway/internal/gatewayapi"
	"github.com/Manoj250/olekara/api-gateway/internal/limit"
	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/chattest"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
	"github.com/Manoj250/olekara/libs/go/iamclient"
)

const allowedSends = 10

type world struct {
	t       *testing.T
	iam     *iamclient.Memory
	clock   *clock.Manual
	store   *scylla.Memory
	broker  *kafka.Memory
	handler http.Handler
	token   string
	userID  uuid.UUID
	chatID  uuid.UUID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{
		t: t, iam: iamclient.NewMemory(), clock: clock.NewManual(time.UnixMilli(1_800_000_000_000)),
		store: scylla.NewMemory(), broker: kafka.NewMemory(4),
	}
	w.handler = gateway.NewHandler(gateway.Config{
		TickMembers: 2, Parallelism: 4,
		Sends:          limit.Config{Allowed: allowedSends, Window: time.Second},
		BroadcastSends: limit.Config{Allowed: 1, Window: time.Second},
	}, gateway.Deps{
		Messages: w.store, Watermarks: w.store, Producer: w.broker, IAM: w.iam, Clock: w.clock,
	}, httpserver.NewOptions(1<<17, slog.New(slog.DiscardHandler), nil))
	w.token, w.userID = w.iam.LogIn()
	w.chatID = w.iam.AddChat(commonapi.Group, w.userID)

	return w
}

func (w *world) auth() []string { return []string{"Authorization", "Bearer " + w.token} }

func (w *world) path() string { return "/v1/chats/" + w.chatID.String() + "/messages" }

func (w *world) saved(chatID uuid.UUID, head int64) {
	w.t.Helper()
	for seq := range head {
		messages := []chat.Message{chattest.NewMessage(chatID, seq+1)}
		if err := w.store.PutMessages(w.t.Context(), messages); err != nil {
			w.t.Fatal(err)
		}
	}
	if err := w.store.RaiseHead(w.t.Context(), chatID, head); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) receipts(userID uuid.UUID, delivered, read int64) {
	w.t.Helper()
	mark := chat.Watermark{ChatID: w.chatID, UserID: userID, Delivered: delivered, Read: read}
	if err := w.store.RaiseWatermark(w.t.Context(), mark); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) history(query string) gatewayapi.MessagePage {
	w.t.Helper()

	return apitest.Get[gatewayapi.MessagePage](
		w.t, w.handler, "GET", w.path()+query, "", w.auth()...,
	)
}

func (w *world) code(method, target, body string) string {
	w.t.Helper()
	_, failure := apitest.Do(w.t, w.handler, method, target, body, w.auth()...)

	return failure.Code
}

func newMessage(payload []byte) string {
	return fmt.Sprintf(`{"msg_id":%q,"payload":%q}`,
		uuid.NewV7(), base64.StdEncoding.EncodeToString(payload))
}

func TestHistoryPagesInEveryDirection(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.saved(w.chatID, 7)
	for query, want := range map[string]struct {
		seqs []int64
		more bool
	}{
		"?limit=3":              {[]int64{5, 6, 7}, true},
		"?limit=7":              {[]int64{1, 2, 3, 4, 5, 6, 7}, false},
		"?limit=3&before_seq=5": {[]int64{2, 3, 4}, true},
		"?limit=3&before_seq=3": {[]int64{1, 2}, false},
		"?limit=3&after_seq=2":  {[]int64{3, 4, 5}, true},
		"?limit=3&after_seq=4":  {[]int64{5, 6, 7}, false},
		"?after_seq=7":          {[]int64{}, false},
	} {
		page := w.history(query)
		seqs := make([]int64, len(page.Messages))
		for i, message := range page.Messages {
			seqs[i] = message.Seq
		}
		if !slices.Equal(seqs, want.seqs) || page.HasMore != want.more {
			t.Errorf("%s = %v, more = %t, want %+v", query, seqs, page.HasMore, want)
		}
	}
	if got := w.code("GET", w.path()+"?after_seq=1&before_seq=3", ""); got != "REQUEST_INVALID" {
		t.Errorf("both cursors = %q, want invalid", got)
	}
}

func TestOnlyTheNewestPageCarriesWatermarks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.saved(w.chatID, 3)
	w.receipts(w.userID, 2, 2)
	newest := w.history("")

	want := gatewayapi.Watermark{UserId: w.userID, LastDeliveredSeq: 2, LastReadSeq: 2}
	if newest.Watermarks == nil || !slices.Equal(*newest.Watermarks, []gatewayapi.Watermark{want}) {
		t.Errorf("watermarks = %v, want %v", newest.Watermarks, want)
	}
	if older := w.history("?before_seq=3"); older.Watermarks != nil {
		t.Errorf("older page has watermarks %v", *older.Watermarks)
	}
}

func TestBigGroupsShowNoWatermarks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, bob := w.iam.LogIn()
	_, carol := w.iam.LogIn()
	w.chatID = w.iam.AddChat(commonapi.Group, w.userID, bob, carol)
	w.receipts(bob, 1, 1)

	if page := w.history(""); page.Watermarks != nil {
		t.Errorf("watermarks = %v, want none", *page.Watermarks)
	}
}

func TestABroadcastShowsNoWatermarks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.chatID = w.iam.AddChat(commonapi.Broadcast, w.userID)
	w.receipts(w.userID, 1, 1)

	if page := w.history(""); page.Watermarks != nil {
		t.Errorf("watermarks = %v, want none", *page.Watermarks)
	}
}

func TestOutsidersCannotTellThatAChatExists(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	existing := w.iam.AddChat(commonapi.Group, uuid.NewV7())
	for name, chatID := range map[string]uuid.UUID{"existing": existing, "made up": uuid.NewV7()} {
		w.chatID = chatID
		read := w.code("GET", w.path(), "")
		send := w.code("POST", w.path(), newMessage([]byte("hi")))
		if read != "CHAT_NOT_FOUND" || send != "CHAT_NOT_FOUND" {
			t.Errorf("%s: read = %q, send = %q", name, read, send)
		}
	}
}

func TestSendQueuesUnderTheCallersIdentity(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if code := w.code("POST", w.path(), newMessage([]byte("hi"))); code != "" {
		t.Fatal(code)
	}
	records, err := w.broker.Join(bus.TopicMessages, "test").Poll(t.Context(), 10)
	if err != nil {
		t.Fatal(err)
	}
	message, err := chat.DecodeMessage(records[0].Value)
	if err != nil || message.SenderID != w.userID || string(message.Payload) != "hi" ||
		records[0].Key != w.chatID.String() || !message.CreatedAt.Equal(w.clock.Now()) {
		t.Errorf("record = %+v, %v", message, err)
	}
}

func TestABlockedDirectChatRefusesMessages(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, bob := w.iam.LogIn()
	w.chatID = w.iam.AddChat(commonapi.Direct, w.userID, bob)
	w.iam.Block(w.chatID)

	if got := w.code("POST", w.path(), newMessage([]byte("hi"))); got != "CHAT_SEND_FORBIDDEN" {
		t.Errorf("code = %q, want forbidden", got)
	}
	w.history("")
}

func TestPayloadsStopAt64KiB(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if got := w.code("POST", w.path(), newMessage(make([]byte, 1<<16))); got != "" {
		t.Errorf("64 KiB = %q, want accepted", got)
	}
	if got := w.code("POST", w.path(), newMessage(make([]byte, 1<<16+3))); got != "REQUEST_INVALID" {
		t.Errorf("over 64 KiB = %q, want invalid", got)
	}
}

func TestAFailedSendIsReportedAsRetryable(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.broker.Fail("Produce", fault.ErrBusUnavailable)
	body := newMessage([]byte("hi"))
	status, failure := apitest.Do(t, w.handler, "POST", w.path(), body, w.auth()...)

	if status != 503 || failure.Code != "BUS_UNAVAILABLE" || !failure.Retryable {
		t.Errorf("got %d %+v", status, failure)
	}
}

func TestAUserWhoSendsTooFastWaitsForTheNextWindow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	send := func() (int, commonapi.Error) {
		return apitest.Do(t, w.handler, "POST", w.path(), newMessage([]byte("hi")), w.auth()...)
	}
	for range allowedSends {
		if status, _ := send(); status != http.StatusAccepted {
			t.Fatalf("got %d within the allowance", status)
		}
	}
	status, failure := send()
	if status != http.StatusTooManyRequests ||
		failure.Code != "REQUEST_LIMITED" || !failure.Retryable {
		t.Errorf("got %d %+v", status, failure)
	}
	w.token, w.userID = w.iam.LogIn()
	w.chatID = w.iam.AddChat(commonapi.Group, w.userID)
	if status, _ := send(); status != http.StatusAccepted {
		t.Errorf("another user got %d", status)
	}
}

func TestSendingWorksAgainInTheNextWindow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for range allowedSends + 1 {
		w.code("POST", w.path(), newMessage([]byte("hi")))
	}
	w.clock.Advance(time.Second)

	if got := w.code("POST", w.path(), newMessage([]byte("hi"))); got != "" {
		t.Errorf("got %q in a new window", got)
	}
}

func TestTheInboxShowsLastMessagesAndUnreadCounts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.saved(w.chatID, 5)
	w.receipts(w.userID, 4, 2)
	empty := w.iam.AddChat(commonapi.Group, w.userID)
	first := apitest.Get[gatewayapi.InboxPage](
		t, w.handler, "GET", "/v1/inbox?limit=1", "", w.auth()...,
	)
	if len(first.Items) != 1 || first.Next == nil {
		t.Fatalf("first page = %+v", first)
	}
	got := first.Items[0]
	if got.Chat.ChatId != w.chatID || got.LastSeq != 5 || got.UnreadCount != 3 ||
		got.LastMessage == nil || got.LastMessage.Seq != 5 {
		t.Errorf("item = %+v, want last 5 and 3 unread", got)
	}
	last := apitest.Get[gatewayapi.InboxPage](
		t, w.handler, "GET", "/v1/inbox?limit=1&after="+first.Next.String(), "", w.auth()...,
	)
	if len(last.Items) != 1 || last.Next != nil || last.Items[0].Chat.ChatId != empty ||
		last.Items[0].LastMessage != nil || last.Items[0].UnreadCount != 0 {
		t.Errorf("last page = %+v, want the empty chat", last)
	}
}

func TestABroadcastHasItsOwnTopic(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.chatID = w.iam.AddChat(commonapi.Broadcast)
	body := fmt.Sprintf(`{"msg_id":%q,"payload":"aGk="}`, uuid.NewV7())
	if code := w.code("POST", w.path(), body); code != "" {
		t.Fatal(code)
	}

	records, err := w.broker.Join(bus.TopicBroadcast, "test").Poll(t.Context(), 1)
	if err != nil || records[0].Key != w.chatID.String() {
		t.Errorf("records = %v, %v, want one under the chat", records, err)
	}
}

func TestSlowModeAppliesToBroadcastsOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	send := func() string { return w.code("POST", w.path(), newMessage([]byte("hi"))) }
	group, stream := w.chatID, w.iam.AddChat(commonapi.Broadcast)
	w.chatID = stream
	if first, second := send(), send(); first != "" || second != "REQUEST_LIMITED" {
		t.Errorf("got %q then %q, want the second refused", first, second)
	}
	w.chatID = group
	if first, second := send(), send(); first != "" || second != "" {
		t.Errorf("got %q then %q in a group", first, second)
	}
	w.chatID = stream
	w.clock.Advance(time.Second)
	if got := send(); got != "" {
		t.Errorf("got %q in a new window", got)
	}
}

func TestABroadcastCountsNothingAsUnread(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	stream := w.iam.AddChat(commonapi.Broadcast, w.userID)
	w.saved(stream, 3)

	inbox := apitest.Get[gatewayapi.InboxPage](
		t, w.handler, "GET", "/v1/inbox", "", w.auth()...)
	for _, item := range inbox.Items {
		if item.Chat.ChatId == stream && (item.UnreadCount != 0 || item.LastMessage == nil) {
			t.Errorf("item = %+v, want the last message and nothing unread", item)
		}
	}
}
