package iam_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"google.golang.org/protobuf/proto"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/iam/internal/internalapi"
	"github.com/Manoj250/olekara/iam/internal/publicapi"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
)

type world struct {
	*iamtest.IAM

	t *testing.T
}

type person struct {
	world   *world
	name    string
	id      uuid.UUID
	token   string
	session uuid.UUID
	control <-chan []byte
}

func newWorld(t *testing.T) *world {
	t.Helper()

	return &world{iamtest.Start(t), t}
}

func (w *world) person(name string) *person {
	w.t.Helper()
	body := fmt.Sprintf(`{"username":%q,"password":%q}`, name, iamtest.Password)
	user := apitest.Get[publicapi.User](w.t, w.Public, "POST", "/v1/users", body)
	p := &person{
		world: w, name: name, id: user.UserId,
		control: w.Redis.Subscribe(fanout.ControlChannel(user.UserId)),
	}
	p.logIn(uuid.NewV7())

	return p
}

func logInBody(name, secret string, device uuid.UUID) string {
	return fmt.Sprintf(`{"username":%q,"password":%q,"device_id":%q,"device_name":"phone"}`,
		name, secret, device)
}

func (p *person) logIn(device uuid.UUID) {
	p.world.t.Helper()
	session := apitest.Get[publicapi.NewSession](
		p.world.t, p.world.Public, "POST", "/v1/sessions", logInBody(p.name, iamtest.Password, device),
	)
	p.token, p.session = session.Token, session.Session.SessionId
}

func (p *person) do(method, target, body string) string {
	p.world.t.Helper()
	_, failure := apitest.Do(
		p.world.t, p.world.Public, method, target, body, "Authorization", "Bearer "+p.token,
	)

	return failure.Code
}

func get[T any](p *person, method, target, body string) T {
	p.world.t.Helper()

	return apitest.Get[T](
		p.world.t, p.world.Public, method, target, body, "Authorization", "Bearer "+p.token,
	)
}

func (p *person) must(method, target, body string) {
	p.world.t.Helper()
	if code := p.do(method, target, body); code != "" {
		p.world.t.Fatalf("%s %s: %s", method, target, code)
	}
}

func (p *person) createChat(kind iam.Kind, others ...*person) uuid.UUID {
	p.world.t.Helper()
	body := fmt.Sprintf(`{"kind":%q,"member_ids":%s}`, kind, ids(others...))

	return get[commonapi.Chat](p, "POST", "/v1/chats", body).ChatId
}

func ids(people ...*person) string {
	quoted := make([]string, len(people))
	for i, p := range people {
		quoted[i] = strconv.Quote(p.id.String())
	}

	return "[" + strings.Join(quoted, ",") + "]"
}

func (p *person) access(chatID uuid.UUID) internalapi.Access {
	p.world.t.Helper()
	body := fmt.Sprintf(`{"checks":[{"chat_id":%q,"user_id":%q}]}`, chatID, p.id)
	answer := internal[internalapi.CheckAccess200JSONResponse](
		p.world, "POST", "/svc/v1/access", body,
	)

	return answer.Answers[0]
}

func internal[T any](w *world, method, target, body string) T {
	w.t.Helper()

	return apitest.Get[T](
		w.t, w.Internal, method, target, body, httpserver.KeyHeader, iamtest.ServiceKey)
}

func (p *person) role(chatID uuid.UUID) publicapi.Role {
	p.world.t.Helper()
	page := get[publicapi.MemberPage](p, "GET", members(chatID), "")
	for _, member := range page.Members {
		if member.UserId == p.id {
			return member.Role
		}
	}

	return ""
}

func members(chatID uuid.UUID) string { return "/v1/chats/" + chatID.String() + "/members" }

func (p *person) in(chatID uuid.UUID) string { return members(chatID) + "/" + p.id.String() }

// event returns the next control event, or nil when none was published.
func (p *person) event() *events.ControlEvent {
	p.world.t.Helper()
	select {
	case value := <-p.control:
		var event events.ControlEvent
		if err := proto.Unmarshal(value, &event); err != nil {
			p.world.t.Fatal(err)
		}

		return &event
	default:
		return nil
	}
}
