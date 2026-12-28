// Package ops tells operators how a service is doing.
package ops

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/errgroup"

	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/ops/opsapi"
	"github.com/Manoj250/olekara/libs/go/service"
)

const (
	timeout = 10 * time.Second // Prometheus gives up on a scrape after this long.
	maxBody = 1                // Neither endpoint takes one.
)

type Monitor struct {
	Registry *prometheus.Registry
	// Log also counts what it logs, by error code.
	Log *slog.Logger

	address string
	key     string
}

func New(env *service.Env, log *slog.Logger) *Monitor {
	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	return &Monitor{
		Registry: registry, Log: slog.New(countErrors(log.Handler(), registry)),
		address: env.Text("OPS_ADDRESS", ":9090"), key: env.Text("METRICS_API_KEY", ""),
	}
}

// Serve answers operators while the jobs run, and stops them all when one fails.
func (m *Monitor) Serve(ctx context.Context, jobs ...func(context.Context) error) error {
	group, ctx := errgroup.WithContext(ctx)
	for _, job := range jobs {
		group.Go(func() error { return job(ctx) })
	}
	group.Go(func() error { return httpserver.Run(ctx, m.address, timeout, m.Handler()) })

	return group.Wait() //nolint:wrapcheck // our own error, passed through
}

func (m *Monitor) Handler() http.Handler {
	// Probes would drown out the service's own requests, so they are not measured.
	options := httpserver.NewOptions(maxBody, m.Log, nil)
	options.Auth = httpserver.Auth{"serviceKey": httpserver.ServiceKey(m.key)}
	routes := opsapi.Handler(endpoints{promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})})

	return httpserver.NewHandler(httpserver.MustSpec(opsapi.GetSpec()), routes, options)
}

type endpoints struct{ metrics http.Handler }

func (endpoints) GetHealth(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

func (e endpoints) GetMetrics(w http.ResponseWriter, r *http.Request) { e.metrics.ServeHTTP(w, r) }
