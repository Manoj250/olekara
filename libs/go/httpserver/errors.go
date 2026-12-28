package httpserver

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Manoj250/olekara/libs/go/commonapi"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func statusOf(failure *fault.Error) int {
	switch failure.Code {
	case fault.ErrRequestInvalid.Code:
		return http.StatusBadRequest
	case fault.ErrTokenInvalid.Code, fault.ErrServiceKeyInvalid.Code,
		fault.ErrCredentialsInvalid.Code:
		return http.StatusUnauthorized
	case fault.ErrChatAdminRequired.Code, fault.ErrChatCreatorFixed.Code,
		fault.ErrChatSendForbidden.Code:
		return http.StatusForbidden
	case fault.ErrRouteNotFound.Code, fault.ErrUserNotFound.Code, fault.ErrSessionNotFound.Code,
		fault.ErrChatNotFound.Code, fault.ErrMemberNotFound.Code:
		return http.StatusNotFound
	case fault.ErrUsernameTaken.Code, fault.ErrChatNotGroup.Code,
		fault.ErrChatNotBroadcast.Code:
		return http.StatusConflict
	case fault.ErrChatKindDisabled.Code, fault.ErrPasswordCommon.Code:
		return http.StatusUnprocessableEntity
	case fault.ErrLoginLimited.Code, fault.ErrRequestLimited.Code:
		return http.StatusTooManyRequests
	}
	if failure.Retryable {
		return http.StatusServiceUnavailable
	}

	return http.StatusInternalServerError
}

// Fail is the one place an HTTP error is logged and answered.
func (o Options) Fail(w http.ResponseWriter, r *http.Request, err error) {
	failure := fault.From(err)
	requestID := fmt.Sprint(r.Context().Value(requestIDKey{}))
	status := statusOf(failure)
	level := slog.LevelInfo
	if status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	o.Log.LogAttrs(r.Context(), level, "request failed",
		slog.String("code", failure.Code), slog.String("request_id", requestID),
		slog.String("method", r.Method), slog.Int("status", status),
		slog.String("error", err.Error()))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(commonapi.Error{ //nolint:errcheck,errchkjson // the client is gone
		Code: failure.Code, Message: failure.Message,
		Retryable: failure.Retryable, RequestId: requestID,
	})
}

func (o Options) Reject(w http.ResponseWriter, r *http.Request, err error) {
	o.Fail(w, r, fault.ErrRequestInvalid.Wrap(err))
}
