package ops

import (
	"context"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// errorCounter works because every handled error is logged once, with its code.
type errorCounter struct {
	slog.Handler

	errors *prometheus.CounterVec
}

func countErrors(log slog.Handler, registry prometheus.Registerer) slog.Handler {
	return errorCounter{log, promauto.With(registry).NewCounterVec(prometheus.CounterOpts{
		Name: "errors_total", Help: "Handled errors by code.",
	}, []string{"code"})}
}

func (c errorCounter) Handle(ctx context.Context, record slog.Record) error {
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == "code" {
			c.errors.WithLabelValues(attr.Value.String()).Inc()
		}

		return true
	})

	return c.Handler.Handle(ctx, record) //nolint:wrapcheck // slog's own error, passed through
}

func (c errorCounter) WithAttrs(attrs []slog.Attr) slog.Handler {
	return errorCounter{c.Handler.WithAttrs(attrs), c.errors}
}

func (c errorCounter) WithGroup(name string) slog.Handler {
	return errorCounter{c.Handler.WithGroup(name), c.errors}
}
