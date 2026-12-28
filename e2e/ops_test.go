package e2e_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// operations runs after the other scenarios, so every service has something to report.
func operations(t *testing.T, d *deployment) {
	t.Helper()
	pair(t, d, "operations")
	for name, series := range map[string][]string{
		"iam": {
			`http_request_duration_seconds_count{route="POST /v1/users",status="201"}`,
			`http_request_duration_seconds_count{route="POST /svc/v1/sessions/verify",status="200"}`,
		},
		"api-gateway":    {`errors_total{code="REQUEST_LIMITED"}`},
		"message-writer": {`batch_records_count{topic="messages"}`},
		"receipt-writer": {`batch_duration_seconds_count{topic="receipts"}`},
		"ws-gateway":     {`channel_frame_duration_seconds_count{event="send"}`, "sockets_open"},
	} {
		metrics := make([]string, 0, len(d.ops[name]))
		for _, address := range d.ops[name] {
			awaitListener(t, address)
			for _, probe := range []struct {
				path, key string
				status    int
			}{
				{"/healthz", "", http.StatusOK},
				{"/metrics", "", http.StatusUnauthorized},
				{"/metrics", serviceKey, http.StatusUnauthorized},
			} {
				if status, _ := scrape(t, address, probe.path, probe.key); status != probe.status {
					t.Errorf("%s %s with key %q: %d, want %d",
						name, probe.path, probe.key, status, probe.status)
				}
			}
			_, text := scrape(t, address, "/metrics", metricsKey)
			metrics = append(metrics, text)
		}
		for _, wanted := range series {
			if !slices.ContainsFunc(metrics, func(text string) bool { return reported(text, wanted) }) {
				t.Errorf("%s did not report %s", name, wanted)
			}
		}
	}
	for _, public := range append(d.pods, d.iam, d.gateway) {
		if status, _ := scrape(t, public, "/metrics", metricsKey); status != http.StatusNotFound {
			t.Errorf("clients can reach metrics on %s: %d", public, status)
		}
	}
}

func scrape(t *testing.T, address, path, key string) (int, string) {
	t.Helper()
	url := "http://" + address + path
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	must(t, err)
	if key != "" {
		request.Header.Set("X-Api-Key", key)
	}
	response, err := http.DefaultClient.Do(request)
	must(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	must(t, err)

	return response.StatusCode, string(body)
}

// reported wants more than zero, which is what an unused metric shows.
func reported(metrics, series string) bool {
	for line := range strings.Lines(metrics) {
		if value, ok := strings.CutPrefix(line, series+" "); ok && strings.TrimSpace(value) != "0" {
			return true
		}
	}

	return false
}
