package iamclient

import (
	"context"
	"sync"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/iamclient/iamapi"
)

type memberKey struct {
	chatID, after uuid.UUID
	limit         int
}

type memberPage struct {
	users   []uuid.UUID
	more    bool
	expires time.Time
}

// memberCache may be stale for its TTL: it only decides who hears that something is new.
type memberCache struct {
	ttl   time.Duration
	limit int
	clock clock.Clock

	mu    sync.Mutex
	pages map[memberKey]memberPage
}

func newMemberCache(config Config, clock clock.Clock) *memberCache {
	return &memberCache{
		ttl: config.MemberTTL, limit: config.MemberPages, clock: clock,
		pages: map[memberKey]memberPage{},
	}
}

func (m *memberCache) get(key memberKey) (memberPage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	page, ok := m.pages[key]

	return page, ok && m.clock.Now().Before(page.expires)
}

// put starts over when full, which is rare and costs only repeated lookups.
func (m *memberCache) put(key memberKey, page memberPage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.pages) >= m.limit {
		clear(m.pages)
	}
	page.expires = m.clock.Now().Add(m.ttl)
	m.pages[key] = page
}

func (c *Client) MemberPage(
	ctx context.Context, chatID, after uuid.UUID, limit int,
) ([]uuid.UUID, bool, error) {
	key := memberKey{chatID, after, limit}
	if page, ok := c.members.get(key); ok {
		return page.users, page.more, nil
	}
	params := &iamapi.ListMemberIDsParams{Limit: &limit}
	if after != uuid.Nil() {
		params.After = &after
	}
	response, err := c.api.ListMemberIDsWithResponse(ctx, chatID, params)
	if err != nil {
		return nil, false, fault.ErrIAMUnavailable.Wrap(err)
	}
	if response.JSON200 == nil {
		return nil, false, refusal(response.JSONDefault)
	}
	page := memberPage{users: response.JSON200.UserIds, more: response.JSON200.Next != nil}
	c.members.put(key, page)

	return page.users, page.more, nil
}
