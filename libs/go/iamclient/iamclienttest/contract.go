// Package iamclienttest holds what services rely on iam for. Fake and real service must pass it.
package iamclienttest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/iamclient"
)

type IAM interface {
	Verify(ctx context.Context, token string) (httpserver.Caller, error)
	Access(ctx context.Context, chatID, userID uuid.UUID) (iamclient.Access, error)
	UserChats(
		ctx context.Context, userID uuid.UUID, after *uuid.UUID, limit int,
	) ([]commonapi.Chat, *uuid.UUID, error)
	MemberPage(
		ctx context.Context, chatID, after uuid.UUID, limit int,
	) ([]uuid.UUID, bool, error)
}

type World struct {
	IAM   IAM
	LogIn func() (token string, userID uuid.UUID)
	Chat  func(kind commonapi.ChatKind, users ...uuid.UUID) uuid.UUID
	// Block makes the first user block the second, who share this direct chat.
	Block func(chatID, blocker, blocked uuid.UUID)
}

func Run(t *testing.T, start func(t *testing.T) World) {
	t.Helper()
	for name, test := range map[string]func(*testing.T, World){
		"a token resolves to its user":        token,
		"only members have access":            access,
		"everyone may use a broadcast":        broadcast,
		"a block stops sending, not reading":  block,
		"members come in pages, in order":     members,
		"a user's chats come in stable pages": chats,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t, start(t))
		})
	}
}

func token(t *testing.T, w World) {
	t.Helper()
	token, userID := w.LogIn()
	caller, err := w.IAM.Verify(t.Context(), token)
	if err != nil || caller.UserID != userID || caller.SessionID == uuid.Nil() {
		t.Errorf("caller = %+v, %v, want %v", caller, err, userID)
	}
	if _, err := w.IAM.Verify(t.Context(), "wrong"); !errors.Is(err, fault.ErrTokenInvalid) {
		t.Errorf("err = %v, want an invalid token", err)
	}
}

func access(t *testing.T, w World) {
	t.Helper()
	_, member := w.LogIn()
	chatID := w.Chat(commonapi.Group, member)
	wantAccess(t, w, chatID, member, iamclient.Access{
		CanRead: true, CanSend: true, Kind: commonapi.Group,
	})
	wantAccess(t, w, chatID, uuid.NewV7(), iamclient.Access{})
	wantAccess(t, w, uuid.NewV7(), member, iamclient.Access{})
}

func broadcast(t *testing.T, w World) {
	t.Helper()
	_, creator := w.LogIn()
	_, viewer := w.LogIn()
	chatID := w.Chat(commonapi.Broadcast, creator)
	wantAccess(t, w, chatID, viewer, iamclient.Access{
		CanRead: true, CanSend: true, Kind: commonapi.Broadcast,
	})
}

func block(t *testing.T, w World) {
	t.Helper()
	_, alice := w.LogIn()
	_, bob := w.LogIn()
	chatID := w.Chat(commonapi.Direct, alice, bob)
	w.Block(chatID, alice, bob)
	blocked := iamclient.Access{CanRead: true, Kind: commonapi.Direct}
	wantAccess(t, w, chatID, alice, blocked)
	wantAccess(t, w, chatID, bob, blocked)
}

func members(t *testing.T, w World) {
	t.Helper()
	users := make([]uuid.UUID, 3)
	for i := range users {
		_, users[i] = w.LogIn()
	}
	chatID := w.Chat(commonapi.Group, users[1], users[2], users[0])
	first, more, err := w.IAM.MemberPage(t.Context(), chatID, uuid.Nil(), 2)
	if err != nil || !more || !slices.Equal(first, users[:2]) {
		t.Errorf("first page = %v, more = %t, err = %v", first, more, err)
	}
	last, more, err := w.IAM.MemberPage(t.Context(), chatID, users[1], 2)
	if err != nil || more || !slices.Equal(last, users[2:]) {
		t.Errorf("last page = %v, more = %t, err = %v", last, more, err)
	}
	none, more, err := w.IAM.MemberPage(t.Context(), uuid.NewV7(), uuid.Nil(), 2)
	if err != nil || more || len(none) != 0 {
		t.Errorf("unknown chat = %v, more = %t, err = %v", none, more, err)
	}
}

func chats(t *testing.T, w World) {
	t.Helper()
	_, userID := w.LogIn()
	first, second := w.Chat(commonapi.Group, userID), w.Chat(commonapi.Group, userID)
	page, next, err := w.IAM.UserChats(t.Context(), userID, nil, 1)
	if err != nil || next == nil || len(page) != 1 || page[0].ChatId != first {
		t.Fatalf("first page = %v, next = %v, err = %v", page, next, err)
	}
	page, next, err = w.IAM.UserChats(t.Context(), userID, next, 1)
	if err != nil || next != nil || len(page) != 1 || page[0].ChatId != second {
		t.Errorf("last page = %v, next = %v, err = %v", page, next, err)
	}
}

func wantAccess(t *testing.T, w World, chatID, userID uuid.UUID, want iamclient.Access) {
	t.Helper()
	got, err := w.IAM.Access(t.Context(), chatID, userID)
	if err != nil || got != want {
		t.Errorf("access = %+v, %v, want %+v", got, err, want)
	}
}
