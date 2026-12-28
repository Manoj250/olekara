// Package apitest calls HTTP handlers in memory.
package apitest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Manoj250/olekara/libs/go/commonapi"
)

func send(
	t *testing.T, handler http.Handler, method, target, body string, headers []string,
) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		request.Header.Set(headers[i], headers[i+1])
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	return response
}

// Do returns the status, and the error body when there is one.
func Do(
	t *testing.T, handler http.Handler, method, target, body string, headers ...string,
) (int, commonapi.Error) {
	t.Helper()
	response := send(t, handler, method, target, body, headers)
	var failure commonapi.Error
	if response.Code >= http.StatusBadRequest {
		decode(t, response, &failure)
	}

	return response.Code, failure
}

// Get fails the test unless the call succeeds, and returns its decoded body.
func Get[T any](
	t *testing.T, handler http.Handler, method, target, body string, headers ...string,
) T {
	t.Helper()
	response := send(t, handler, method, target, body, headers)
	var result T
	if response.Code >= http.StatusBadRequest {
		t.Fatalf("%s %s: %d %s", method, target, response.Code, response.Body)
	}
	if response.Body.Len() > 0 {
		decode(t, response, &result)
	}

	return result
}

func decode(t *testing.T, response *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), into); err != nil {
		t.Fatalf("body %q: %v", response.Body, err)
	}
}

// Transport carries a client's requests straight to a handler, without a network.
type Transport struct{ Handler http.Handler }

func (t Transport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err //nolint:wrapcheck // as a real transport does
	}
	received := request.Clone(request.Context())
	if received.Body == nil {
		received.Body = http.NoBody // As a real server guarantees.
	}
	response := httptest.NewRecorder()
	t.Handler.ServeHTTP(response, received)

	return response.Result(), nil
}
