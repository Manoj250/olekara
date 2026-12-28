package bus_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/ops/opstest"
)

// handleBatch takes two seconds over three records.
func handleBatch(t *testing.T, result error) string {
	t.Helper()
	registry := prometheus.NewRegistry()
	synctest.Test(t, func(t *testing.T) {
		broker := kafka.NewMemory(1)
		for range 3 {
			if err := broker.Produce(t.Context(), "topic", "key", nil); err != nil {
				t.Fatal(err)
			}
		}
		consumer := bus.Measure(broker.Join("topic", "group"), "topic", registry)
		err := bus.Step(t.Context(), consumer, 10, func(context.Context, []bus.Record) error {
			<-time.After(2 * time.Second)

			return result
		})
		if !errors.Is(err, result) {
			t.Fatal(err)
		}
	})

	return opstest.Metrics(t, registry, "batch_records", "batch_duration_seconds")
}

func TestABatchIsMeasuredFromPollToCommit(t *testing.T) {
	t.Parallel()
	metrics := handleBatch(t, nil)

	for _, line := range []string{
		`batch_records_sum{topic="topic"} 3`, `batch_records_count{topic="topic"} 1`,
		`batch_duration_seconds_sum{topic="topic"} 2`, `batch_duration_seconds_count{topic="topic"} 1`,
	} {
		if !strings.Contains(metrics, line) {
			t.Errorf("metrics = %s, want %s", metrics, line)
		}
	}
}

func TestWaitingForRecordsIsNotBatchTime(t *testing.T) {
	t.Parallel()
	registry := prometheus.NewRegistry()
	synctest.Test(t, func(t *testing.T) {
		broker := kafka.NewMemory(1)
		consumer := bus.Measure(broker.Join("topic", "group"), "topic", registry)
		time.AfterFunc(time.Hour, func() {
			if err := broker.Produce(t.Context(), "topic", "key", nil); err != nil {
				t.Error(err)
			}
		})
		err := bus.Step(t.Context(), consumer, 10,
			func(context.Context, []bus.Record) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
	})

	metrics := opstest.Metrics(t, registry, "batch_duration_seconds")
	if !strings.Contains(metrics, `batch_duration_seconds_sum{topic="topic"} 0`) {
		t.Errorf("metrics = %s, want no time", metrics)
	}
}

func TestAnUncommittedBatchIsNotCounted(t *testing.T) {
	t.Parallel()
	metrics := handleBatch(t, errors.New("failed"))

	for _, line := range []string{
		`batch_records_count{topic="topic"} 0`, `batch_duration_seconds_count{topic="topic"} 0`,
	} {
		if !strings.Contains(metrics, line) {
			t.Errorf("metrics = %s, want %s", metrics, line)
		}
	}
}
