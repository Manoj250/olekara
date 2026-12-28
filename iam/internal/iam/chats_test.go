package iam_test

import (
	"fmt"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/internalapi"
	"github.com/Manoj250/olekara/iam/internal/publicapi"
	"github.com/Manoj250/olekara/libs/go/commonapi"
)

const (
	promote = `{"role":"admin"}`
	dismiss = `{"role":"member"}`
)

func TestTheCreatorIsAdminAndOthersAreNot(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	group := alice.createChat(iam.KindGroup, bob)

	if alice.role(group) != publicapi.RoleAdmin || bob.role(group) != publicapi.RoleMember {
		t.Errorf("alice = %s, bob = %s", alice.role(group), bob.role(group))
	}
}

func TestADirectChatIsReused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")

	if alice.createChat(iam.KindDirect, bob) != bob.createChat(iam.KindDirect, alice) {
		t.Error("made two direct chats for one pair")
	}
}

func TestBadChatsAreRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	stranger := &person{id: uuid.NewV7()}
	for name, test := range map[string]struct {
		kind   iam.Kind
		others []*person
		code   string
	}{
		"direct with self":   {iam.KindDirect, []*person{alice}, "REQUEST_INVALID"},
		"direct with nobody": {iam.KindDirect, nil, "REQUEST_INVALID"},
		"direct with three":  {iam.KindDirect, []*person{alice, bob}, "REQUEST_INVALID"},
		"unknown member":     {iam.KindGroup, []*person{stranger}, "USER_NOT_FOUND"},
	} {
		body := fmt.Sprintf(`{"kind":%q,"member_ids":%s}`, test.kind, ids(test.others...))
		if got := alice.do("POST", "/v1/chats", body); got != test.code {
			t.Errorf("%s: code = %q, want %q", name, got, test.code)
		}
	}
}

func TestADisabledKindIsRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.Service.ChatKinds = []iam.Kind{iam.KindGroup}

	got := w.person("alice").do("POST", "/v1/chats", `{"kind":"broadcast","member_ids":[]}`)
	if got != "CHAT_KIND_DISABLED" {
		t.Errorf("code = %q, want disabled", got)
	}
}

func TestOnlyAdminsManageAGroup(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	group := alice.createChat(iam.KindGroup, bob)
	chat := "/v1/chats/" + group.String()
	add := `{"user_ids":` + ids(carol) + `}`
	for name, code := range map[string]string{
		"add":    bob.do("POST", members(group), add),
		"rename": bob.do("PATCH", chat, `{"title":"mine"}`),
		"role":   bob.do("PATCH", bob.in(group), promote),
		"remove": bob.do("DELETE", alice.in(group), ""),
	} {
		if code != "CHAT_ADMIN_REQUIRED" {
			t.Errorf("%s by a member = %q, want admin required", name, code)
		}
	}
	if got := carol.do("POST", members(group), add); got != "CHAT_NOT_FOUND" {
		t.Errorf("an outsider got %q, want not found", got)
	}
	alice.must("PATCH", bob.in(group), promote)
	bob.must("POST", members(group), add)
	bob.must("PATCH", chat, `{"title":"ours"}`)

	if got := get[commonapi.Chat](carol, "GET", chat, "").Title; got != "ours" {
		t.Errorf("title = %q, want ours", got)
	}
}

func TestMembersMayAddWhenThePolicyAllowsIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	group := alice.createChat(iam.KindGroup, bob)
	alice.must("PATCH", "/v1/chats/"+group.String(), `{"add_policy":"members"}`)
	bob.must("POST", members(group), `{"user_ids":`+ids(carol)+`}`)

	if carol.role(group) != publicapi.RoleMember {
		t.Error("carol was not added")
	}
	if got := carol.event().GetAccessChanged().GetChatId(); got != group.String() {
		t.Errorf("event for %q, want the group", got)
	}
}

func TestTheCreatorCannotBeRemovedOrDismissed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	group := alice.createChat(iam.KindGroup, bob)
	alice.must("PATCH", bob.in(group), promote)

	if got := bob.do("DELETE", alice.in(group), ""); got != "CHAT_CREATOR_FIXED" {
		t.Errorf("remove = %q", got)
	}
	if got := bob.do("PATCH", alice.in(group), dismiss); got != "CHAT_CREATOR_FIXED" {
		t.Errorf("dismiss = %q", got)
	}
}

func TestARemovedMemberLosesAccessBeforeTheCallReturns(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	group := alice.createChat(iam.KindGroup, bob)
	if !bob.access(group).CanSend {
		t.Fatal("bob should have access")
	}
	alice.must("DELETE", bob.in(group), "")

	if got := bob.access(group); got != (internalapi.Access{}) {
		t.Errorf("access = %+v, want none", got)
	}
	if got := bob.event().GetAccessChanged().GetChatId(); got != group.String() {
		t.Errorf("event for %q, want the group", got)
	}
}

func TestWhenTheLastAdminLeavesTheOldestMemberTakesOver(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	group := alice.createChat(iam.KindGroup)
	for _, next := range []*person{carol, bob} {
		w.Clock.Advance(time.Minute)
		alice.must("POST", members(group), `{"user_ids":`+ids(next)+`}`)
	}
	alice.must("DELETE", alice.in(group), "")

	if carol.role(group) != publicapi.RoleAdmin || bob.role(group) != publicapi.RoleMember {
		t.Errorf("carol = %s, bob = %s", carol.role(group), bob.role(group))
	}
	bob.must("DELETE", bob.in(group), "")
	carol.must("DELETE", carol.in(group), "")
}

func TestAGroupIsNeverLeftWithoutAnAdmin(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	group := alice.createChat(iam.KindGroup, bob)
	w.Clock.Advance(time.Minute)
	alice.must("POST", members(group), `{"user_ids":`+ids(carol)+`}`)
	alice.must("PATCH", carol.in(group), promote)
	alice.must("DELETE", alice.in(group), "")
	carol.must("PATCH", carol.in(group), `{"role":"member"}`)

	if bob.role(group) != publicapi.RoleAdmin || carol.role(group) != publicapi.RoleMember {
		t.Errorf("bob = %s, carol = %s", bob.role(group), carol.role(group))
	}
}

func TestADirectChatHasNoAdminControls(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	direct := alice.createChat(iam.KindDirect, bob)
	for name, code := range map[string]string{
		"leave":   alice.do("DELETE", alice.in(direct), ""),
		"rename":  alice.do("PATCH", "/v1/chats/"+direct.String(), `{"title":"x"}`),
		"add":     alice.do("POST", members(direct), `{"user_ids":`+ids(bob)+`}`),
		"promote": alice.do("PATCH", alice.in(direct), promote),
	} {
		if code != "CHAT_NOT_GROUP" {
			t.Errorf("%s = %q, want not a group", name, code)
		}
	}
}

func TestABlockStopsTheDirectChatForBoth(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob := w.person("alice"), w.person("bob")
	direct, group := alice.createChat(iam.KindDirect, bob), alice.createChat(iam.KindGroup, bob)
	alice.must("PUT", "/v1/blocks/"+bob.id.String(), "")

	if alice.access(direct).CanSend || bob.access(direct).CanSend || !bob.access(group).CanSend {
		t.Error("a block must stop the direct chat only")
	}
	if alice.event().GetAccessChanged() == nil || bob.event().GetAccessChanged() == nil {
		t.Error("both sides' pods must hear about it")
	}
	page := get[publicapi.UserIdPage](alice, "GET", "/v1/blocks", "")
	if !slices.Equal(page.UserIds, []uuid.UUID{bob.id}) {
		t.Errorf("blocks = %v, want bob", page.UserIds)
	}
	alice.must("DELETE", "/v1/blocks/"+bob.id.String(), "")
	if !bob.access(direct).CanSend {
		t.Error("still blocked")
	}
}

func TestInternalPagesFollowTheCursor(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	alice, bob, carol := w.person("alice"), w.person("bob"), w.person("carol")
	group := alice.createChat(iam.KindGroup, bob, carol)
	path := "/svc/v1/chats/" + group.String() + "/members?limit=2"
	first := internal[internalapi.ListMemberIDs200JSONResponse](w, "GET", path, "")
	if len(first.UserIds) != 2 || first.Next == nil {
		t.Fatalf("first page = %+v", first)
	}
	last := internal[internalapi.ListMemberIDs200JSONResponse](
		w, "GET", path+"&after="+first.Next.String(), "",
	)
	if len(last.UserIds) != 1 || last.Next != nil {
		t.Errorf("last page = %+v", last)
	}
	chats := internal[internalapi.ListUserChats200JSONResponse](
		w, "GET", "/svc/v1/users/"+bob.id.String()+"/chats", "",
	)
	if len(chats.Chats) != 1 || chats.Chats[0].ChatId != group {
		t.Errorf("bob's chats = %+v", chats.Chats)
	}
}
