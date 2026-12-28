package iam

import (
	"context"
	"net/http"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/internalapi"
	"github.com/Manoj250/olekara/iam/internal/publicapi"
	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/httpserver"
)

func NewPublicHandler(service *Service, options httpserver.Options) http.Handler {
	verify := func(ctx context.Context, token string) (httpserver.Caller, error) {
		session, err := service.Verify(ctx, token)

		return httpserver.Caller{
			UserID: session.UserID, SessionID: session.ID, DeviceID: session.DeviceID,
			ExpiresAt: session.ExpiresAt,
		}, err
	}
	options.Auth = httpserver.Auth{"bearer": httpserver.Bearer(verify)}
	strict := publicapi.NewStrictHandlerWithOptions(
		public{service}, nil, publicapi.StrictHTTPServerOptions{
			RequestErrorHandlerFunc: options.Reject, ResponseErrorHandlerFunc: options.Fail,
		},
	)
	routes := publicapi.HandlerWithOptions(strict, publicapi.StdHTTPServerOptions{
		ErrorHandlerFunc: options.Reject,
	})

	return httpserver.NewHandler(httpserver.MustSpec(publicapi.GetSpec()), routes, options)
}

func NewInternalHandler(service *Service, key string, options httpserver.Options) http.Handler {
	options.Auth = httpserver.Auth{"serviceKey": httpserver.ServiceKey(key)}
	strict := internalapi.NewStrictHandlerWithOptions(
		internal{service}, nil, internalapi.StrictHTTPServerOptions{
			RequestErrorHandlerFunc: options.Reject, ResponseErrorHandlerFunc: options.Fail,
		},
	)
	routes := internalapi.HandlerWithOptions(strict, internalapi.StdHTTPServerOptions{
		ErrorHandlerFunc: options.Reject,
	})

	return httpserver.NewHandler(httpserver.MustSpec(internalapi.GetSpec()), routes, options)
}

func caller(ctx context.Context) uuid.UUID { return httpserver.CallerFrom(ctx).UserID }

// pageOf relies on the spec's validator, which fills in the default limit.
func pageOf(after *uuid.UUID, limit *int) Page {
	page := Page{Limit: *limit}
	if after != nil {
		page.After = *after
	}

	return page
}

func mapped[From, To any](rows []From, convert func(From) To) []To {
	result := make([]To, len(rows))
	for i, row := range rows {
		result[i] = convert(row)
	}

	return result
}

func next[T any](rows []T, more bool, id func(T) uuid.UUID) *uuid.UUID {
	if !more {
		return nil
	}

	return new(id(rows[len(rows)-1]))
}

func chatBody(chat Chat) commonapi.Chat {
	return commonapi.Chat{
		ChatId: chat.ID, Kind: commonapi.ChatKind(chat.Kind), Title: chat.Title,
		AddPolicy: commonapi.AddPolicy(chat.AddPolicy), CreatedAt: chat.CreatedAt,
	}
}

func itself(id uuid.UUID) uuid.UUID { return id }

func (c Chat) id() uuid.UUID { return c.ID }

func (m Member) id() uuid.UUID { return m.UserID }
