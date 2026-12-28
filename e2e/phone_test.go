package e2e_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	password = "correct horse"
	maxFrame = 1 << 17
	// Longer than a Redis reconnect and a Kafka failover together.
	patience = 30 * time.Second
)

// phone is a client that knows only the two public APIs and the WebSocket.
type phone struct {
	*deployment

	userID  string
	session string
	token   string
	socket  *websocket.Conn
	refs    int
	frames  chan frame
	paused  sync.Mutex // Held by a test to make the phone stop reading.
	unread  []frame
}

type frame struct {
	ref, topic, event string
	payload           map[string]any
}

func (d *deployment) signUp(t *testing.T, name string) *phone {
	t.Helper()
	p := &phone{deployment: d}
	p.must(t, "POST", d.iam, "/v1/users", map[string]any{"username": name, "password": password})
	login := p.must(t, "POST", d.iam, "/v1/sessions", map[string]any{
		"username": name, "password": password, "device_id": uuid.NewV7(), "device_name": "phone",
	})
	p.token = login["token"].(string)
	p.userID = login["user_id"].(string)
	p.session = login["session"].(map[string]any)["session_id"].(string)

	return p
}

func (p *phone) call(
	t *testing.T, method, address, path string, body any,
) (int, map[string]any) {
	t.Helper()
	encoded, err := json.Marshal(body)
	must(t, err)
	request, err := http.NewRequestWithContext(
		t.Context(), method, "http://"+address+path, bytes.NewReader(encoded))
	must(t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+p.token)
	response, err := http.DefaultClient.Do(request)
	must(t, err)
	defer response.Body.Close()
	answer, err := io.ReadAll(response.Body)
	must(t, err)
	var decoded map[string]any
	if len(answer) > 0 {
		must(t, json.Unmarshal(answer, &decoded))
	}

	return response.StatusCode, decoded
}

func (p *phone) must(t *testing.T, method, address, path string, body any) map[string]any {
	t.Helper()
	status, answer := p.call(t, method, address, path, body)
	if status >= http.StatusBadRequest {
		t.Fatalf("%s %s = %d %v", method, path, status, answer)
	}

	return answer
}

func (p *phone) createChat(t *testing.T, kind string, others ...*phone) string {
	t.Helper()
	members := make([]string, len(others))
	for i, other := range others {
		members[i] = other.userID
	}
	body := map[string]any{"kind": kind, "member_ids": members}
	if kind == "group" {
		body["title"] = "group"
	}

	return p.must(t, "POST", p.iam, "/v1/chats", body)["chat_id"].(string)
}

func (p *phone) history(t *testing.T, chatID, query string) ([]int, []string) {
	t.Helper()
	page := p.must(t, "GET", p.gateway, "/v1/chats/"+chatID+"/messages"+query, nil)
	messages := page["messages"].([]any)
	seqs, texts := make([]int, len(messages)), make([]string, len(messages))
	for i, item := range messages {
		message := item.(map[string]any)
		seqs[i], texts[i] = int(message["seq"].(float64)), text(t, message)
	}

	return seqs, texts
}

func (p *phone) connect(t *testing.T, pod string) {
	t.Helper()
	token := base64.RawURLEncoding.EncodeToString([]byte(p.token))
	socket, _, err := websocket.Dial(t.Context(),
		"ws://"+pod+"/socket/websocket?vsn=2.0.0",
		&websocket.DialOptions{Subprotocols: []string{"phoenix", "base64url.bearer.phx." + token}})
	must(t, err)
	socket.SetReadLimit(maxFrame)
	p.socket, p.frames = socket, make(chan frame, 1000)
	t.Cleanup(func() { _ = socket.CloseNow() })
	go p.read(t.Context())
	p.mustPush(t, "inbox", "phx_join", nil)
}

func (p *phone) read(ctx context.Context) {
	defer close(p.frames)
	for {
		var parts []any
		if wsjson.Read(ctx, p.socket, &parts) != nil {
			return
		}
		p.paused.Lock()
		p.paused.Unlock() //nolint:staticcheck // waiting is all it is for
		ref, _ := parts[1].(string)
		p.frames <- frame{
			ref, parts[2].(string), parts[3].(string), parts[4].(map[string]any),
		}
	}
}

// push returns the reply's status and body.
func (p *phone) push(
	t *testing.T, topic, event string, payload map[string]any,
) (string, map[string]any) {
	t.Helper()
	p.refs++
	ref := strconv.Itoa(p.refs)
	if payload == nil {
		payload = map[string]any{}
	}
	// One join per topic, so the topic can name its own join.
	must(t, wsjson.Write(t.Context(), p.socket, []any{topic, ref, topic, event, payload}))
	reply := p.await(t, topic, func(f frame) bool { return f.event == "phx_reply" && f.ref == ref })

	return reply["status"].(string), reply["response"].(map[string]any)
}

func (p *phone) mustPush(t *testing.T, topic, event string, payload map[string]any) {
	t.Helper()
	if status, body := p.push(t, topic, event, payload); status != "ok" {
		t.Fatalf("%s %s = %s %v", topic, event, status, body)
	}
}

func (p *phone) open(t *testing.T, chatID string) {
	t.Helper()
	p.mustPush(t, "chat:"+chatID, "phx_join", nil)
}

func (p *phone) say(t *testing.T, chatID, words string) {
	t.Helper()
	p.mustPush(t, "chat:"+chatID, "send", message(words))
}

func (p *phone) hears(t *testing.T, chatID, words string) map[string]any {
	t.Helper()

	return p.await(t, "chat:"+chatID, func(f frame) bool {
		return f.event == "message" && text(t, f.payload) == words
	})
}

func (p *phone) awaitEvent(t *testing.T, topic, event string) map[string]any {
	t.Helper()

	return p.await(t, topic, func(f frame) bool { return f.event == event })
}

func (p *phone) await(t *testing.T, topic string, wanted func(frame) bool) map[string]any {
	t.Helper()
	for i, f := range p.unread {
		if f.topic == topic && wanted(f) {
			p.unread = append(p.unread[:i], p.unread[i+1:]...)

			return f.payload
		}
	}
	timeout := time.After(patience)
	for {
		select {
		case f, open := <-p.frames:
			if !open {
				t.Fatalf("the socket closed while waiting on %s", topic)
			}
			if f.topic == topic && wanted(f) {
				return f.payload
			}
			p.unread = append(p.unread, f)
		case <-timeout:
			t.Fatalf("nothing on %s; unread: %v", topic, p.unread)
		}
	}
}

func (p *phone) awaitClosed(t *testing.T) {
	t.Helper()
	timeout := time.After(patience)
	for {
		select {
		case _, open := <-p.frames:
			if !open {
				return
			}
		case <-timeout:
			t.Fatal("the socket is still open")
		}
	}
}

func message(words string) map[string]any {
	return map[string]any{
		"msg_id": uuid.NewV7(), "payload": base64.StdEncoding.EncodeToString([]byte(words)),
	}
}

func text(t *testing.T, message map[string]any) string {
	t.Helper()
	words, err := base64.StdEncoding.DecodeString(message["payload"].(string))
	must(t, err)

	return string(words)
}
