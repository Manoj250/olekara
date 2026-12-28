package ops_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
	"github.com/Manoj250/olekara/libs/go/ops"
	"github.com/Manoj250/olekara/libs/go/ops/opstest"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

func newMonitor(t *testing.T, log io.Writer) *ops.Monitor {
	t.Helper()
	env := servicetest.Env(map[string]string{
		"OPS_ADDRESS": "127.0.0.1:0", "METRICS_API_KEY": "key",
	})
	monitor := ops.New(env, slog.New(slog.NewJSONHandler(log, nil)))
	if err := env.Err(); err != nil {
		t.Fatal(err)
	}

	return monitor
}

func TestHealthIsOpenAndMetricsNeedTheKey(t *testing.T) {
	t.Parallel()
	handler := newMonitor(t, io.Discard).Handler()
	for name, test := range map[string]struct {
		target, key string
		status      int
		code        string
	}{
		"health":             {"/healthz", "", 200, ""},
		"metrics":            {"/metrics", "key", 200, ""},
		"metrics, no key":    {"/metrics", "", 401, "AUTH_SERVICE_KEY_INVALID"},
		"metrics, wrong key": {"/metrics", "guess", 401, "AUTH_SERVICE_KEY_INVALID"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, failure := apitest.Do(t, handler, "GET", test.target, "", "X-Api-Key", test.key)
			if status != test.status || failure.Code != test.code {
				t.Errorf("got %d %q, want %d %q", status, failure.Code, test.status, test.code)
			}
		})
	}
}

func TestAMissingMetricsKeyStopsTheStart(t *testing.T) {
	t.Parallel()
	env := servicetest.Env(nil)
	ops.New(env, slog.New(slog.DiscardHandler))

	if err := env.Err(); err == nil || !strings.Contains(err.Error(), "METRICS_API_KEY") {
		t.Errorf("err = %v, want it to name METRICS_API_KEY", err)
	}
}

func TestEveryLoggedErrorCodeIsCounted(t *testing.T) {
	t.Parallel()
	var output strings.Builder
	monitor := newMonitor(t, &output)
	log := monitor.Log.With(slog.String("component", "test"))
	log.LogAttrs(t.Context(), slog.LevelWarn, "retrying", slog.String("code", "DB_TIMEOUT"))
	log.LogAttrs(t.Context(), slog.LevelWarn, "retrying", slog.String("code", "DB_TIMEOUT"))
	log.LogAttrs(t.Context(), slog.LevelInfo, "started")

	got := opstest.Metrics(t, monitor.Registry, "errors_total")
	if !strings.HasSuffix(got, "\nerrors_total{code=\"DB_TIMEOUT\"} 2\n") {
		t.Errorf("metrics = %s, want only DB_TIMEOUT, twice", got)
	}
	if lines := strings.Count(output.String(), `"component":"test"`); lines != 3 {
		t.Errorf("logged %d lines, want 3: %s", lines, &output)
	}
}

func TestOneFailedJobStopsTheOthers(t *testing.T) {
	t.Parallel()
	errBroken := errors.New("broken")
	err := newMonitor(t, io.Discard).Serve(t.Context(),
		func(context.Context) error { return errBroken },
		func(ctx context.Context) error {
			<-ctx.Done()

			return nil
		})

	if !errors.Is(err, errBroken) {
		t.Errorf("err = %v, want %v", err, errBroken)
	}
}
