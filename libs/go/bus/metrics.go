package bus

import (
	"context"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type measured struct {
	Consumer

	records  prometheus.Histogram
	duration prometheus.Histogram
	polled   *prometheus.Timer
}

// Measure reports each committed batch: its size, and the time since its poll.
func Measure(consumer Consumer, topic string, registry prometheus.Registerer) Consumer {
	metrics := promauto.With(
		prometheus.WrapRegistererWith(prometheus.Labels{"topic": topic}, registry))

	return &measured{
		Consumer: consumer,
		records: metrics.NewHistogram(prometheus.HistogramOpts{
			Name: "batch_records", Help: "Records per committed batch.",
			Buckets: []float64{1, 10, 100, 500, 1000, 5000},
		}),
		duration: metrics.NewHistogram(prometheus.HistogramOpts{
			Name: "batch_duration_seconds", Help: "Time from polling a batch to committing it.",
		}),
	}
}

func (m *measured) Poll(ctx context.Context, limit int) ([]Record, error) {
	records, err := m.Consumer.Poll(ctx, limit)
	m.polled = prometheus.NewTimer(m.duration)

	return records, err
}

func (m *measured) Commit(ctx context.Context, records []Record) error {
	if err := m.Consumer.Commit(ctx, records); err != nil {
		return err
	}
	m.polled.ObserveDuration()
	m.records.Observe(float64(len(records)))

	return nil
}
