// Package e2e_test runs every service as its own process and uses them as a phone would.
package e2e_test

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The most that one history request may ask for.
const pageLimit = 100

func TestServicesWorkTogether(t *testing.T) { //nolint:tparallel // the scenarios share it
	t.Parallel()
	d := deploy(t)
	// In order, because the last one replaces a process that the others need.
	for _, scenario := range []struct {
		name string
		run  func(*testing.T, *deployment)
	}{
		{"a message crosses pods and its ticks come back", messageAndTicks},
		{"a closed chat only pings the inbox", closedChat},
		{"a retried message is stored once", retriedMessage},
		{"a removed member loses access at once", removedMember},
		{"a blocked user is refused", blockedUser},
		{"logging out closes the socket", loggedOut},
		{"a broadcast is open to all, in slow mode, with bans", broadcastChat},
		{"a flood of messages is refused on both gateways", floodedChat},
		{"a phone that stops reading is cut off and catches up", stalledPhone},
		{"a Redis restart is announced and live delivery returns", redisRestart},
		{"every service reports its health and what it did", operations},
		{"a killed writer loses and repeats nothing", killedWriter},
	} {
		if !t.Run(scenario.name, func(t *testing.T) { scenario.run(t, d) }) {
			return
		}
	}
}

// pair connects two people through different pods.
func pair(t *testing.T, d *deployment, name string) (*phone, *phone) {
	t.Helper()
	alice, bob := d.signUp(t, name+"_alice"), d.signUp(t, name+"_bob")
	alice.connect(t, d.pods[0])
	bob.connect(t, d.pods[1])

	return alice, bob
}

func messageAndTicks(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "ticks")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.open(t, chatID)
	alice.say(t, chatID, "hello")

	received := bob.hears(t, chatID, "hello")
	if received["seq"] != 1.0 || received["sender_id"] != alice.userID {
		t.Fatalf("bob received %v", received)
	}
	bob.mustPush(t, "inbox", "receipt", map[string]any{"chat_id": chatID, "kind": "read", "seq": 1})
	tick := alice.awaitEvent(t, "chat:"+chatID, "watermark")
	if tick["user_id"] != bob.userID || tick["kind"] != "read" || tick["seq"] != 1.0 {
		t.Fatalf("alice saw the tick %v", tick)
	}
	if _, texts := alice.history(t, chatID, ""); !slices.Equal(texts, []string{"hello"}) {
		t.Fatalf("history = %v", texts)
	}
}

func closedChat(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "closed")
	chatID := alice.createChat(t, "direct", bob)
	alice.must(t, "POST", d.gateway, "/v1/chats/"+chatID+"/messages", message("over HTTP"))

	ping := bob.awaitEvent(t, "inbox", "notify")
	if ping["chat_id"] != chatID || ping["seq"] != 1.0 || len(ping) != 2 {
		t.Fatalf("bob was pinged with %v", ping)
	}
	awaitHistory(t, bob, chatID, 1)
	inbox := bob.must(t, "GET", d.gateway, "/v1/inbox", nil)
	if item := inbox["items"].([]any)[0].(map[string]any); item["unread_count"] != 1.0 {
		t.Fatalf("inbox item = %v", item)
	}
}

func retriedMessage(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "retry")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	first := message("once")
	alice.mustPush(t, "chat:"+chatID, "send", first)
	alice.mustPush(t, "chat:"+chatID, "send", first)
	alice.say(t, chatID, "twice")

	awaitHistory(t, alice, chatID, 2)
	if _, texts := alice.history(t, chatID, ""); !slices.Equal(texts, []string{"once", "twice"}) {
		t.Fatalf("history = %v", texts)
	}
}

func removedMember(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "removed")
	chatID := alice.createChat(t, "group", bob)
	bob.open(t, chatID)
	alice.must(t, "DELETE", d.iam, "/v1/chats/"+chatID+"/members/"+bob.userID, nil)

	status, _ := bob.call(t, "GET", d.gateway, "/v1/chats/"+chatID+"/messages", nil)
	if status != http.StatusNotFound {
		t.Fatalf("history after removal = %d", status)
	}
	bob.awaitEvent(t, "chat:"+chatID, "phx_close")
	if reply, body := bob.push(t, "chat:"+chatID, "phx_join", nil); reply != "error" {
		t.Fatalf("joining after removal = %v", body)
	}
}

func blockedUser(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "blocked")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.must(t, "PUT", d.iam, "/v1/blocks/"+alice.userID, nil)

	body := message("let me in")
	status, answer := alice.call(t, "POST", d.gateway, "/v1/chats/"+chatID+"/messages", body)
	if status != http.StatusForbidden {
		t.Fatalf("sending while blocked = %d %v", status, answer)
	}
	for deadline := time.Now().Add(patience); ; {
		reply, answer := alice.push(t, "chat:"+chatID, "send", message("let me in"))
		if reply == "error" && answer["code"] == "CHAT_SEND_FORBIDDEN" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the socket still sends: %s %v", reply, answer)
		}
	}
}

func broadcastChat(t *testing.T, d *deployment) {
	host, viewer := pair(t, d, "stream")
	chatID := host.createChat(t, "broadcast")
	host.open(t, chatID)
	viewer.open(t, chatID)
	viewer.say(t, chatID, "hello")

	frame := host.awaitEvent(t, "chat:"+chatID, "messages")
	if heard := frame["messages"].([]any)[0].(map[string]any); text(t, heard) != "hello" {
		t.Fatalf("the host received %v", frame)
	}
	awaitHistory(t, viewer, chatID, 1)
	path := "/v1/chats/" + chatID + "/messages"
	host.must(t, "PUT", d.iam, "/v1/chats/"+chatID+"/bans/"+viewer.userID, nil)
	if status, answer := viewer.call(t, "POST", d.gateway, path, message("spam")); status !=
		http.StatusForbidden {
		t.Fatalf("sending while banned = %d %v", status, answer)
	}
	// One more than two windows allow, because a new one may start on the way.
	for range 3 {
		if _, answer := host.call(t, "POST", d.gateway, path, message("hi")); answer["code"] ==
			"REQUEST_LIMITED" {
			return
		}
	}
	t.Fatal("slow mode took every message")
}

func loggedOut(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "logout")
	alice.must(t, "DELETE", d.iam, "/v1/sessions/"+alice.session, nil)

	alice.awaitEvent(t, "inbox", "session_ended")
	alice.awaitClosed(t)
	bob.mustPush(t, "phoenix", "heartbeat", nil)
}

func killedWriter(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "killed")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.open(t, chatID)
	const count = 300
	want := make([]string, count)
	for i := range want {
		want[i] = strconv.Itoa(i)
		alice.say(t, chatID, want[i])
		if i == count/2 {
			must(t, d.writer.Process.Kill())
		}
	}
	d.startWriter(t)
	bob.hears(t, chatID, want[count-1])

	awaitHistory(t, bob, chatID, count)
	var texts []string
	for after := 0; after < count; after += pageLimit {
		seqs, page := bob.history(t, chatID, fmt.Sprintf("?after_seq=%d&limit=%d", after, pageLimit))
		if seqs[0] != after+1 || seqs[len(seqs)-1] != after+pageLimit {
			t.Fatalf("the page after %d runs from %d to %d", after, seqs[0], seqs[len(seqs)-1])
		}
		texts = append(texts, page...)
	}
	if !slices.Equal(texts, want) {
		t.Fatalf("history = %v", texts)
	}
}

func floodedChat(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "flood")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.open(t, chatID)
	// Twice the allowance, because a new window may start on the way.
	isLimited := func(send func() map[string]any) bool {
		for range 2*sendsPerWindow + 1 {
			if send()["code"] == "REQUEST_LIMITED" {
				return true
			}
		}

		return false
	}
	if !isLimited(func() map[string]any {
		_, answer := alice.push(t, "chat:"+chatID, "send", message("spam"))

		return answer
	}) {
		t.Error("the WebSocket gateway took every message")
	}
	if !isLimited(func() map[string]any {
		path := "/v1/chats/" + chatID + "/messages"
		_, answer := alice.call(t, "POST", alice.gateway, path, message("spam"))

		return answer
	}) {
		t.Error("the HTTP gateway took every message")
	}
	bob.say(t, chatID, "still here")
	alice.hears(t, chatID, "still here")
}

func stalledPhone(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "stalled")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.open(t, chatID)
	// More than the backlog and both kernels' buffers together.
	const count = 300
	picture := strings.Repeat("a", 1<<16)
	bob.paused.Lock()
	for range count {
		alice.say(t, chatID, picture)
	}
	bob.paused.Unlock()
	bob.awaitClosed(t)

	bob.connect(t, d.pods[1])
	bob.open(t, chatID)
	awaitHistory(t, bob, chatID, count)
	seqs, _ := bob.history(t, chatID, "?after_seq=0&limit=1")
	if !slices.Equal(seqs, []int{1}) {
		t.Errorf("catching up starts at %v, want 1", seqs)
	}
}

func redisRestart(t *testing.T, d *deployment) {
	alice, bob := pair(t, d, "redis")
	chatID := alice.createChat(t, "direct", bob)
	alice.open(t, chatID)
	bob.open(t, chatID)
	must(t, d.restartRedis())

	bob.awaitEvent(t, "chat:"+chatID, "gap")
	alice.say(t, chatID, "still here")
	bob.hears(t, chatID, "still here")
}

// awaitHistory waits because messages go out live a moment before they are saved.
func awaitHistory(t *testing.T, p *phone, chatID string, seq int) {
	t.Helper()
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); {
		if seqs, _ := p.history(t, chatID, "?limit=1"); len(seqs) == 1 && seqs[0] >= seq {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("seq %d never reached history", seq)
}
