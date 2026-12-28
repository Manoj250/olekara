package iamclient_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
	"github.com/Manoj250/olekara/libs/go/iamclient"
)

func newClient(clock clock.Clock, answer http.HandlerFunc) *iamclient.Client {
	return iamclient.New(iamclient.Config{
		URL: "http://iam", Key: "key", Timeout: time.Second,
		MemberTTL: time.Minute, MemberPages: 10,
	}, apitest.Transport{Handler: answer}, clock)
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body)) //nolint:errcheck // an in-memory recorder
	}
}

func TestOnlyABadTokenIsTheUsersFault(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]error{
		"AUTH_TOKEN_INVALID":       fault.ErrTokenInvalid,
		"AUTH_SERVICE_KEY_INVALID": fault.ErrIAMUnavailable,
		"INTERNAL":                 fault.ErrIAMUnavailable,
	} {
		body := `{"code":"` + code + `","message":"","request_id":"","retryable":false}`
		_, err := newClient(clock.System{}, answer(http.StatusUnauthorized, body)).
			Verify(t.Context(), "any")
		if !errors.Is(err, want) {
			t.Errorf("%s = %v, want %v", code, err, want)
		}
	}
}

func TestAFailedCallMeansIAMIsUnavailable(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client := newClient(clock.System{}, answer(http.StatusOK, "{}"))

	if _, err := client.Verify(ctx, "any"); !errors.Is(err, fault.ErrIAMUnavailable) {
		t.Errorf("err = %v, want unavailable", err)
	}
}

func TestMemberPagesAreCachedUntilTheTTL(t *testing.T) {
	t.Parallel()
	calls, now := 0, clock.NewManual(time.Unix(0, 0))
	client := newClient(now, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get(httpserver.KeyHeader) != "key" {
			t.Error("called without the service key")
		}
		answer(http.StatusOK, `{"user_ids":[]}`)(w, r)
	})
	chatID := uuid.NewV7()
	for _, want := range []int{1, 1, 2} {
		if _, _, err := client.MemberPage(t.Context(), chatID, uuid.Nil(), 2); err != nil {
			t.Fatal(err)
		}
		if calls != want {
			t.Errorf("calls = %d, want %d", calls, want)
		}
		now.Advance(30 * time.Second)
	}
}
