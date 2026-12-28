// Package iamtest holds the contract every identity store must pass, in-memory or real.
package iamtest

import (
	"errors"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/libs/go/fault"
)

type suite struct {
	iam.Store

	now time.Time
}

func RunStore(t *testing.T, store iam.Store) {
	t.Helper()
	s := suite{store, time.UnixMilli(1_800_000_000_000).UTC()}
	for name, test := range map[string]func(*testing.T){
		"usernames are unique":                    s.uniqueNames,
		"logins are counted per window":           s.countLogins,
		"a device has one session":                s.oneSessionPerDevice,
		"expired sessions are not listed":         s.expiredSessions,
		"a session is deleted by its owner only":  s.deleteSession,
		"expired sessions are deleted in batches": s.deleteExpired,
		"old login windows are forgotten":         s.forgetLogins,
		"a direct chat exists once per pair":      s.directChatOnce,
		"a chat needs real users":                 s.unknownUser,
		"a failed change leaves nothing behind":   s.rollback,
		"adding someone twice reports them once":  s.addTwice,
		"the longest-standing member is found":    s.oldest,
		"members page by id":                      s.memberPages,
		"access hides whether a chat exists":      s.access,
		"a block on either side stops the direct": s.blocks,
		"a broadcast is open to all but banned":   s.bans,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test(t)
		})
	}
}

func (s suite) user(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.NewV7()
	must(t, s.CreateUser(t.Context(), iam.User{ID: id, Username: id.String()}))

	return id
}

func (s suite) chat(t *testing.T, kind iam.Kind, users ...uuid.UUID) iam.Chat {
	t.Helper()
	chat := iam.Chat{
		ID: uuid.NewV7(), Kind: kind, AddPolicy: iam.PolicyAdmins,
		CreatorID: users[0], CreatedAt: s.now,
	}
	members := make([]iam.Member, len(users))
	for i, user := range users {
		joined := s.now.Add(time.Duration(i) * time.Second)
		members[i] = iam.Member{UserID: user, Role: iam.RoleMember, JoinedAt: joined}
	}
	created, _, err := s.CreateChat(t.Context(), chat, members)
	must(t, err)

	return created
}

func (s suite) session(user, device uuid.UUID, expires time.Time) iam.Session {
	id := uuid.NewV7()

	return iam.Session{
		ID: id, UserID: user, DeviceID: device, TokenHash: [32]byte(slices.Repeat(id[:], 2)),
		CreatedAt: s.now, ExpiresAt: expires,
	}
}

func (s suite) uniqueNames(t *testing.T) {
	name := uuid.NewV7().String()
	first := iam.User{ID: uuid.NewV7(), Username: name, PasswordHash: "first"}
	must(t, s.CreateUser(t.Context(), first))
	err := s.CreateUser(t.Context(), iam.User{ID: uuid.NewV7(), Username: name})
	wantFault(t, err, fault.ErrUsernameTaken)
	got, err := s.UserByName(t.Context(), name)
	if err != nil || got != first {
		t.Errorf("got %+v, %v, want the first user", got, err)
	}
	_, err = s.UserByName(t.Context(), "nobody")
	wantFault(t, err, fault.ErrUserNotFound)
}

func (s suite) countLogins(t *testing.T) {
	name := uuid.NewV7().String()
	for _, step := range []struct {
		window time.Time
		want   int
	}{{s.now, 1}, {s.now, 2}, {s.now.Add(time.Hour), 1}} {
		got, err := s.CountLogin(t.Context(), name, step.window)
		if err != nil || got != step.want {
			t.Errorf("count = %d, %v, want %d", got, err, step.want)
		}
	}
}

func (s suite) oneSessionPerDevice(t *testing.T) {
	user, device := s.user(t), uuid.NewV7()
	first := s.session(user, device, s.now.Add(time.Hour))
	second := s.session(user, device, s.now.Add(time.Hour))
	replaced, err := s.PutSession(t.Context(), first)
	must(t, err)
	if replaced != nil {
		t.Errorf("replaced %v, want nothing", replaced)
	}
	replaced, err = s.PutSession(t.Context(), second)
	must(t, err)
	if replaced == nil || replaced.ID != first.ID {
		t.Errorf("replaced %v, want the first", replaced)
	}
	_, err = s.SessionByToken(t.Context(), first.TokenHash)
	wantFault(t, err, fault.ErrTokenInvalid)
	if got, err := s.SessionByToken(t.Context(), second.TokenHash); err != nil || got != second {
		t.Errorf("got %+v, %v, want the second", got, err)
	}
}

func (s suite) expiredSessions(t *testing.T) {
	user := s.user(t)
	live := s.session(user, uuid.NewV7(), s.now.Add(time.Second))
	expired := s.session(user, uuid.NewV7(), s.now)
	for _, session := range []iam.Session{live, expired} {
		_, err := s.PutSession(t.Context(), session)
		must(t, err)
	}
	listed, err := s.Sessions(t.Context(), user, s.now)
	must(t, err)
	if len(listed) != 1 || listed[0].ID != live.ID {
		t.Errorf("listed %v, want only the live one", listed)
	}
	ids := []uuid.UUID{expired.ID, live.ID, uuid.NewV7()}
	got, err := s.LiveSessions(t.Context(), ids, s.now)
	if err != nil || !slices.Equal(got, []uuid.UUID{live.ID}) {
		t.Errorf("live = %v, %v, want only the live one", got, err)
	}
}

func (s suite) deleteSession(t *testing.T) {
	owner, other := s.user(t), s.user(t)
	session := s.session(owner, uuid.NewV7(), s.now.Add(time.Hour))
	_, err := s.PutSession(t.Context(), session)
	must(t, err)
	wantFault(t, s.DeleteSession(t.Context(), other, session.ID), fault.ErrSessionNotFound)
	deleted, err := s.DeleteSessions(t.Context(), owner)
	if err != nil || !slices.Equal(deleted, []uuid.UUID{session.ID}) {
		t.Errorf("deleted %v, %v, want the session", deleted, err)
	}
	wantFault(t, s.DeleteSession(t.Context(), owner, session.ID), fault.ErrSessionNotFound)
}

// deleteExpired and forgetLogins use a time that no other case has rows in.
func (s suite) deleteExpired(t *testing.T) {
	user, now := s.user(t), s.now.Add(-time.Hour)
	live := s.session(user, uuid.NewV7(), now.Add(time.Second))
	expired := s.session(user, uuid.NewV7(), now)
	older := s.session(user, uuid.NewV7(), now.Add(-time.Hour))
	for _, session := range []iam.Session{live, expired, older} {
		_, err := s.PutSession(t.Context(), session)
		must(t, err)
	}
	for _, want := range []int{1, 1, 0} {
		if got, err := s.DeleteExpired(t.Context(), now, 1); err != nil || got != want {
			t.Errorf("deleted %d, %v, want %d", got, err, want)
		}
	}
	for _, session := range []iam.Session{expired, older} {
		_, err := s.SessionByToken(t.Context(), session.TokenHash)
		wantFault(t, err, fault.ErrTokenInvalid)
	}
	if got, err := s.SessionByToken(t.Context(), live.TokenHash); err != nil || got != live {
		t.Errorf("got %+v, %v, want the live one", got, err)
	}
}

func (s suite) forgetLogins(t *testing.T) {
	old, kept, before := uuid.NewV7().String(), uuid.NewV7().String(), s.now.Add(-time.Hour)
	windows := map[string]time.Time{old: before.Add(-time.Second), kept: before}
	for name, window := range windows {
		_, err := s.CountLogin(t.Context(), name, window)
		must(t, err)
	}
	for _, want := range []int{1, 0} {
		if got, err := s.ForgetLogins(t.Context(), before, 1); err != nil || got != want {
			t.Errorf("forgot %d, %v, want %d", got, err, want)
		}
	}
	for name, want := range map[string]int{old: 1, kept: 2} {
		if got, err := s.CountLogin(t.Context(), name, windows[name]); err != nil || got != want {
			t.Errorf("count = %d, %v, want %d", got, err, want)
		}
	}
}

func (s suite) directChatOnce(t *testing.T) {
	first, second := s.user(t), s.user(t)
	chat := s.chat(t, iam.KindDirect, first, second)
	if again := s.chat(t, iam.KindDirect, second, first); again.ID != chat.ID {
		t.Error("made a second direct chat")
	}
	if got, err := s.DirectChat(t.Context(), second, first); err != nil || got.ID != chat.ID {
		t.Errorf("found %v, %v, want %v", got.ID, err, chat.ID)
	}
	_, err := s.DirectChat(t.Context(), first, s.user(t))
	wantFault(t, err, fault.ErrChatNotFound)
}

func (s suite) unknownUser(t *testing.T) {
	chat := iam.Chat{ID: uuid.NewV7(), Kind: iam.KindGroup}
	_, _, err := s.CreateChat(t.Context(), chat, []iam.Member{{UserID: uuid.NewV7()}})
	wantFault(t, err, fault.ErrUserNotFound)
}

func (s suite) rollback(t *testing.T) {
	user := s.user(t)
	chat := s.chat(t, iam.KindGroup, user)
	err := s.ChangeChat(t.Context(), chat.ID, func(tx iam.ChatTx) error {
		must(t, tx.Remove(t.Context(), user))

		return fault.ErrInternal
	})
	wantFault(t, err, fault.ErrInternal)
	_, err = s.Chat(t.Context(), chat.ID, user)
	if err != nil {
		t.Errorf("err = %v, want the member still there", err)
	}
	err = s.ChangeChat(t.Context(), uuid.NewV7(), func(iam.ChatTx) error { return nil })
	wantFault(t, err, fault.ErrChatNotFound)
}

func (s suite) addTwice(t *testing.T) {
	user, added := s.user(t), s.user(t)
	chat := s.chat(t, iam.KindGroup, user)
	must(t, s.ChangeChat(t.Context(), chat.ID, func(tx iam.ChatTx) error {
		got, err := tx.Add(t.Context(), []iam.Member{{UserID: user}, {UserID: added}})
		if !slices.Equal(got, []uuid.UUID{added}) {
			t.Errorf("added %v, want only the new one", got)
		}

		return err
	}))
}

func (s suite) oldest(t *testing.T) {
	newest, oldest := s.user(t), s.user(t)
	chat := s.chat(t, iam.KindGroup, oldest, newest)
	must(t, s.ChangeChat(t.Context(), chat.ID, func(tx iam.ChatTx) error {
		got, err := tx.Oldest(t.Context())
		if err != nil || got.UserID != oldest {
			t.Errorf("oldest = %v, %v", got.UserID, err)
		}
		must(t, tx.SetRole(t.Context(), newest, iam.RoleAdmin))
		has, err := tx.HasAdmin(t.Context())
		if err != nil || !has {
			t.Errorf("has admin = %t, %v", has, err)
		}
		must(t, tx.Remove(t.Context(), newest))
		must(t, tx.Remove(t.Context(), oldest))
		_, err = tx.Oldest(t.Context())
		wantFault(t, err, fault.ErrMemberNotFound)

		return nil
	}))
}

func (s suite) memberPages(t *testing.T) {
	users := []uuid.UUID{s.user(t), s.user(t), s.user(t)}
	chat := s.chat(t, iam.KindGroup, users[2], users[0], users[1])
	first, more, err := s.Members(t.Context(), chat.ID, iam.Page{Limit: 2})
	must(t, err)
	if !more || len(first) != 2 || first[0].UserID != users[0] {
		t.Fatalf("first page = %v, more = %t", first, more)
	}
	page := iam.Page{After: first[1].UserID, Limit: 2}
	last, more, err := s.Members(t.Context(), chat.ID, page)
	if err != nil || more || len(last) != 1 || last[0].UserID != users[2] {
		t.Errorf("last page = %v, more = %t, err = %v", last, more, err)
	}
	chats, more, err := s.UserChats(t.Context(), users[0], iam.Page{Limit: 2})
	if err != nil || more || len(chats) != 1 || chats[0] != chat {
		t.Errorf("chats = %v, more = %t, err = %v", chats, more, err)
	}
}

func (s suite) access(t *testing.T) {
	member, outsider := s.user(t), s.user(t)
	chat := s.chat(t, iam.KindGroup, member)
	got, err := s.Access(t.Context(), []iam.Check{
		{ChatID: chat.ID, UserID: outsider},
		{ChatID: uuid.NewV7(), UserID: member},
		{ChatID: chat.ID, UserID: member},
	})
	want := []iam.Access{{}, {}, {CanRead: true, CanSend: true, Kind: iam.KindGroup}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("access = %v, %v, want %v", got, err, want)
	}
	_, err = s.Chat(t.Context(), chat.ID, outsider)
	wantFault(t, err, fault.ErrChatNotFound)
}

func (s suite) blocks(t *testing.T) {
	blocker, blocked := s.user(t), s.user(t)
	direct := s.chat(t, iam.KindDirect, blocker, blocked)
	group := s.chat(t, iam.KindGroup, blocker, blocked)
	canSend := func(chat iam.Chat, user uuid.UUID) bool {
		got, err := s.Access(t.Context(), []iam.Check{{ChatID: chat.ID, UserID: user}})
		must(t, err)

		return got[0].CanRead && got[0].CanSend
	}
	must(t, s.Block(t.Context(), blocker, blocked))
	must(t, s.Block(t.Context(), blocker, blocked))
	if canSend(direct, blocker) || canSend(direct, blocked) || !canSend(group, blocked) {
		t.Error("a block must stop both sides of the direct chat and nothing else")
	}
	listed, more, err := s.Blocks(t.Context(), blocker, iam.Page{Limit: 2})
	if err != nil || more || !slices.Equal(listed, []uuid.UUID{blocked}) {
		t.Errorf("blocks = %v, more = %t, err = %v", listed, more, err)
	}
	must(t, s.Unblock(t.Context(), blocker, blocked))
	if !canSend(direct, blocked) {
		t.Error("still blocked")
	}
	wantFault(t, s.Block(t.Context(), blocker, uuid.NewV7()), fault.ErrUserNotFound)
}

func (s suite) bans(t *testing.T) {
	creator, viewer := s.user(t), s.user(t)
	stream, group := s.chat(t, iam.KindBroadcast, creator), s.chat(t, iam.KindGroup, creator)
	change := func(apply func(tx iam.ChatTx) error) {
		must(t, s.ChangeChat(t.Context(), stream.ID, apply))
	}
	wantSend := func(want bool) {
		got, err := s.Access(t.Context(), []iam.Check{{ChatID: stream.ID, UserID: viewer}})
		must(t, err)
		if got[0] != (iam.Access{CanRead: true, CanSend: want, Kind: iam.KindBroadcast}) {
			t.Errorf("access = %+v, want sending = %t", got[0], want)
		}
	}
	wantSend(true)
	change(func(tx iam.ChatTx) error { return tx.Ban(t.Context(), viewer) })
	wantSend(false)
	change(func(tx iam.ChatTx) error { return tx.Ban(t.Context(), viewer) })
	change(func(tx iam.ChatTx) error { return tx.Unban(t.Context(), viewer) })
	wantSend(true)
	change(func(tx iam.ChatTx) error {
		wantFault(t, tx.Ban(t.Context(), uuid.NewV7()), fault.ErrUserNotFound)

		return nil
	})
	if got, err := s.Broadcast(t.Context(), stream.ID); err != nil || got != stream {
		t.Errorf("found %+v, %v, want the broadcast", got, err)
	}
	_, err := s.Broadcast(t.Context(), group.ID)
	wantFault(t, err, fault.ErrChatNotFound)
}

func wantFault(t *testing.T, err error, want *fault.Error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want %s", err, want.Code)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
