package iam_test

import (
	"testing"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/libs/go/commonapi"
)

func ban(chatID uuid.UUID, p *person) string {
	return "/v1/chats/" + chatID.String() + "/bans/" + p.id.String()
}

func TestAnyoneMayWatchABroadcast(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, viewer := w.person("alice"), w.person("viewer")
	stream := alice.createChat(iam.KindBroadcast)

	if got := viewer.access(stream); !got.CanRead || !got.CanSend {
		t.Errorf("access = %+v, want reading and sending", got)
	}
	chat := get[commonapi.Chat](viewer, "GET", "/v1/chats/"+stream.String(), "")
	if chat.Kind != commonapi.Broadcast {
		t.Errorf("chat = %+v, want the broadcast", chat)
	}
	if got := viewer.do("GET", members(stream), ""); got != "CHAT_NOT_FOUND" {
		t.Errorf("listing members = %q, want it refused", got)
	}
}

func TestABannedUserMayWatchButNotSend(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, viewer := w.person("alice"), w.person("viewer")
	stream := alice.createChat(iam.KindBroadcast)
	for _, step := range []struct {
		method  string
		canSend bool
	}{{"PUT", false}, {"PUT", false}, {"DELETE", true}} {
		alice.must(step.method, ban(stream, viewer), "")

		if got := viewer.access(stream); !got.CanRead || got.CanSend != step.canSend {
			t.Errorf("%s: access = %+v, want sending = %t", step.method, got, step.canSend)
		}
		if got := viewer.event().GetAccessChanged().GetChatId(); got != stream.String() {
			t.Errorf("%s: announced %q, want the broadcast", step.method, got)
		}
	}
}

func TestBadBansAreRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, viewer := w.person("alice"), w.person("bob"), w.person("viewer")
	stream, group := alice.createChat(iam.KindBroadcast, bob), alice.createChat(iam.KindGroup, bob)
	for name, test := range map[string]struct {
		by     *person
		target string
		code   string
	}{
		"by a member":  {bob, ban(stream, viewer), "CHAT_ADMIN_REQUIRED"},
		"by a viewer":  {viewer, ban(stream, bob), "CHAT_NOT_FOUND"},
		"the creator":  {alice, ban(stream, alice), "CHAT_CREATOR_FIXED"},
		"in a group":   {alice, ban(group, bob), "CHAT_NOT_BROADCAST"},
		"unknown user": {alice, ban(stream, &person{id: uuid.NewV7()}), "USER_NOT_FOUND"},
	} {
		if got := test.by.do("PUT", test.target, ""); got != test.code {
			t.Errorf("%s: code = %q, want %q", name, got, test.code)
		}
	}
}
