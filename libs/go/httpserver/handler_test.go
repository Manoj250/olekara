package httpserver_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
	"github.com/Manoj250/olekara/libs/go/ops/opstest"
)

const spec = `
openapi: 3.0.3
info: { title: test, version: "1" }
security: [{ bearer: [] }]
paths:
  /open:
    get: { operationId: open, security: [], responses: { default: { description: any } } }
  /service:
    get:
      operationId: svc
      security: [{ serviceKey: [] }]
      responses: { default: { description: any } }
  /things:
    get:
      operationId: things
      parameters: [{ name: limit, in: query, schema: { type: integer, maximum: 5, default: 3 } }]
      responses: { default: { description: any } }
    post:
      operationId: add
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties: { name: { type: string, maxLength: 9 } }
      responses: { default: { description: any } }
components:
  securitySchemes:
    bearer: { type: http, scheme: bearer }
    serviceKey: { type: apiKey, in: header, name: X-Api-Key }
`

func newHandler(t *testing.T, log io.Writer, routes map[string]http.HandlerFunc) http.Handler {
	t.Helper()

	return newMeasuredHandler(t, log, routes, nil)
}

func newMeasuredHandler(
	t *testing.T, log io.Writer, routes map[string]http.HandlerFunc, registry prometheus.Registerer,
) http.Handler {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromData([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for pattern, route := range routes {
		mux.HandleFunc(pattern, route)
	}
	verify := func(_ context.Context, token string) (httpserver.Caller, error) {
		if token != "good" {
			return httpserver.Caller{}, fault.ErrTokenInvalid
		}

		return httpserver.Caller{}, nil
	}

	options := httpserver.NewOptions(64, slog.New(slog.NewJSONHandler(log, nil)), registry)
	options.Auth = httpserver.Auth{
		"bearer": httpserver.Bearer(verify), "serviceKey": httpserver.ServiceKey("key"),
	}

	return httpserver.NewHandler(document, mux, options)
}

func ok(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }

func TestTheSpecDecidesWhatIsAllowed(t *testing.T) {
	t.Parallel()
	handler := newHandler(t, io.Discard, map[string]http.HandlerFunc{
		"/open": ok, "/service": ok, "/things": ok,
	})
	bearer := []string{"Authorization", "Bearer good"}
	wrong := []string{"Authorization", "Bearer bad"}
	huge := `{"name":"` + strings.Repeat("a", 99) + `"}`
	for name, test := range map[string]struct {
		method, target, body string
		headers              []string
		status               int
		code                 string
	}{
		"open endpoint":      {"GET", "/open", "", nil, 204, ""},
		"no token":           {"GET", "/things", "", nil, 401, "AUTH_TOKEN_INVALID"},
		"wrong token":        {"GET", "/things", "", wrong, 401, "AUTH_TOKEN_INVALID"},
		"good token":         {"GET", "/things", "", bearer, 204, ""},
		"no service key":     {"GET", "/service", "", bearer, 401, "AUTH_SERVICE_KEY_INVALID"},
		"good service key":   {"GET", "/service", "", []string{"X-Api-Key", "key"}, 204, ""},
		"query out of range": {"GET", "/things?limit=6", "", bearer, 400, "REQUEST_INVALID"},
		"missing field":      {"POST", "/things", "{}", bearer, 400, "REQUEST_INVALID"},
		"valid body":         {"POST", "/things", `{"name":"a"}`, bearer, 204, ""},
		"huge body":          {"POST", "/things", huge, bearer, 400, "REQUEST_INVALID"},
		"unknown path":       {"GET", "/nope", "", bearer, 404, "ROUTE_NOT_FOUND"},
		"unknown method":     {"DELETE", "/things", "", bearer, 404, "ROUTE_NOT_FOUND"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, failure := apitest.Do(t, handler, test.method, test.target, test.body, test.headers...)
			if status != test.status || failure.Code != test.code {
				t.Errorf("got %d %q, want %d %q", status, failure.Code, test.status, test.code)
			}
		})
	}
}

func TestDefaultsComeFromTheSpec(t *testing.T) {
	t.Parallel()
	limit := ""
	handler := newHandler(t, io.Discard, map[string]http.HandlerFunc{
		"/things": func(w http.ResponseWriter, r *http.Request) {
			limit = r.URL.Query().Get("limit")
			ok(w, r)
		},
	})
	apitest.Do(t, handler, "GET", "/things", "", "Authorization", "Bearer good")

	if limit != "3" {
		t.Errorf("limit = %q, want 3", limit)
	}
}

func TestAPanicIsHiddenFromTheClientAndLogged(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	handler := newHandler(t, &log, map[string]http.HandlerFunc{
		"/open": func(http.ResponseWriter, *http.Request) { panic("secret detail") },
	})
	status, failure := apitest.Do(t, handler, "GET", "/open", "")

	if status != 500 || failure.Code != "INTERNAL" || strings.Contains(failure.Message, "secret") {
		t.Errorf("got %d %+v", status, failure)
	}
	if !strings.Contains(log.String(), failure.RequestId) ||
		!strings.Contains(log.String(), "secret detail") {
		t.Errorf("log = %s, want the request id and the cause", &log)
	}
}

func TestRejectedValuesAreNotLogged(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	handler := newHandler(t, &log, nil)
	apitest.Do(t, handler, "POST", "/things", `{"name":"my secret text"}`,
		"Authorization", "Bearer good")

	if strings.Contains(log.String(), "secret") || !strings.Contains(log.String(), "/name") {
		t.Errorf("log = %s, want the field and not its value", &log)
	}
}

func TestServiceKeyMustNotBeEmpty(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("an empty key was accepted")
		}
	}()
	httpserver.ServiceKey("")
}

func TestRequestsAreMeasuredByRouteAndStatus(t *testing.T) {
	t.Parallel()
	registry := prometheus.NewRegistry()
	handler := newMeasuredHandler(t, io.Discard, map[string]http.HandlerFunc{
		"/things": ok, "/open": func(http.ResponseWriter, *http.Request) { panic("broken") },
		"/service": func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("X", "y") },
	}, registry)
	apitest.Do(t, handler, "GET", "/things", "", "Authorization", "Bearer good")
	apitest.Do(t, handler, "GET", "/things", "")
	apitest.Do(t, handler, "GET", "/service", "", "X-Api-Key", "key")
	apitest.Do(t, handler, "GET", "/open", "")
	apitest.Do(t, handler, "MADEUP", "/stranger", "")

	metrics := opstest.Metrics(t, registry, "http_request_duration_seconds")
	for _, labels := range []string{
		`route="GET /things",status="204"`, `route="GET /things",status="401"`,
		`route="GET /service",status="200"`, `route="GET /open",status="500"`,
		`route="unknown",status="404"`,
	} {
		if !strings.Contains(metrics, "seconds_count{"+labels+"} 1\n") {
			t.Errorf("metrics = %s, want one request with %s", metrics, labels)
		}
	}
	if strings.Contains(metrics, "MADEUP") || strings.Contains(metrics, "stranger") {
		t.Errorf("metrics = %s, repeats what a stranger sent", metrics)
	}
}

func TestABodyOverTheLimitClosesTheConnection(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(newHandler(t, io.Discard, nil))
	defer server.Close()
	body := strings.NewReader(`{"name":"` + strings.Repeat("a", 99) + `"}`)
	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodPost, server.URL+"/things", body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer good")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if err := response.Body.Close(); err != nil {
		t.Fatal(err)
	}

	if response.StatusCode != http.StatusBadRequest || !response.Close {
		t.Errorf("got %d, closing = %t", response.StatusCode, response.Close)
	}
}
