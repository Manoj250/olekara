// Package iamclient lets the other services ask iam.
package iamclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/iamclient/iamapi"
	"github.com/Manoj250/olekara/libs/go/service"
)

// Go keeps two by default, and would reconnect for almost every call under load.
const idleConnections = 64

var errAnswer = errors.New("iam refused")

type Config struct {
	URL         string
	Key         string
	Timeout     time.Duration
	MemberTTL   time.Duration
	MemberPages int
}

func LoadConfig(env *service.Env) Config {
	return Config{
		URL: env.Text("IAM_URL", ""), Key: env.Text("SERVICE_API_KEY", ""),
		// An access check sits in front of every request, so a slow one must fail fast.
		Timeout:     env.Duration("IAM_TIMEOUT", 2*time.Second),
		MemberTTL:   env.Duration("MEMBER_TTL", 10*time.Second),
		MemberPages: env.Number("MEMBER_PAGES", 1000), // 16 MB at most.
	}
}

// Access is all zero both for an unknown chat and for one the user is not in.
type Access struct {
	CanRead, CanSend bool
	Kind             commonapi.ChatKind
}

// Transport is the real network; tests pass an in-memory one instead.
func Transport() http.RoundTripper {
	return &http.Transport{MaxIdleConnsPerHost: idleConnections, IdleConnTimeout: time.Minute}
}

type Client struct {
	api     *iamapi.ClientWithResponses
	members *memberCache
}

func New(config Config, transport http.RoundTripper, clock clock.Clock) *Client {
	api, err := iamapi.NewClientWithResponses(config.URL,
		iamapi.WithHTTPClient(&http.Client{Transport: transport, Timeout: config.Timeout}),
		iamapi.WithRequestEditorFn(func(_ context.Context, request *http.Request) error {
			request.Header.Set(httpserver.KeyHeader, config.Key)

			return nil
		}))
	if err != nil {
		panic(err)
	}

	return &Client{api, newMemberCache(config, clock)}
}

func (c *Client) Verify(ctx context.Context, token string) (httpserver.Caller, error) {
	body := iamapi.VerifySessionJSONRequestBody{Token: token}
	response, err := c.api.VerifySessionWithResponse(ctx, body)
	if err != nil {
		return httpserver.Caller{}, fault.ErrIAMUnavailable.Wrap(err)
	}
	if response.JSON200 == nil {
		return httpserver.Caller{}, refusal(response.JSONDefault)
	}

	return httpserver.Caller{
		UserID: response.JSON200.UserId, SessionID: response.JSON200.SessionId,
		DeviceID: response.JSON200.DeviceId, ExpiresAt: response.JSON200.ExpiresAt,
	}, nil
}

func (c *Client) Access(ctx context.Context, chatID, userID uuid.UUID) (Access, error) {
	response, err := c.api.CheckAccessWithResponse(ctx, iamapi.CheckAccessJSONRequestBody{
		Checks: []iamapi.AccessCheck{{ChatId: chatID, UserId: userID}},
	})
	if err != nil {
		return Access{}, fault.ErrIAMUnavailable.Wrap(err)
	}
	if response.JSON200 == nil || len(response.JSON200.Answers) != 1 {
		return Access{}, refusal(response.JSONDefault)
	}

	answer := response.JSON200.Answers[0]

	access := Access{CanRead: answer.CanRead, CanSend: answer.CanSend}
	if answer.Kind != nil {
		access.Kind = *answer.Kind
	}

	return access, nil
}

// UserChats returns one page and the cursor of the next, which is nil on the last page.
func (c *Client) UserChats(
	ctx context.Context, userID uuid.UUID, after *uuid.UUID, limit int,
) ([]commonapi.Chat, *uuid.UUID, error) {
	response, err := c.api.ListUserChatsWithResponse(ctx, userID,
		&iamapi.ListUserChatsParams{After: after, Limit: &limit})
	if err != nil {
		return nil, nil, fault.ErrIAMUnavailable.Wrap(err)
	}
	if response.JSON200 == nil {
		return nil, nil, refusal(response.JSONDefault)
	}

	return response.JSON200.Chats, response.JSON200.Next, nil
}

// refusal passes on only what is the end user's doing; the rest is between services.
func refusal(answer *commonapi.Error) error {
	if answer == nil {
		return fault.ErrIAMUnavailable
	}
	if answer.Code == fault.ErrTokenInvalid.Code {
		return fault.ErrTokenInvalid
	}

	return fault.ErrIAMUnavailable.Wrap(fmt.Errorf("%w: %s", errAnswer, answer.Code))
}
