// Package bustest holds the contract every broker must keep, in-memory or real.
package bustest

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Manoj250/olekara/libs/go/bus"
)

const quiet = 300 * time.Millisecond

type Broker struct {
	bus.Producer

	// Join adds a member to a group, and returns how to leave it.
	Join func(t *testing.T, topic, group string) (bus.Consumer, func())
}

// The cases double as topic names, so they cannot disturb each other.
func cases() map[string]func(*testing.T, Broker, string) {
	return map[string]func(*testing.T, Broker, string){
		"one-key-keeps-its-order":          order,
		"uncommitted-records-come-back":    replay,
		"committed-records-do-not":         committed,
		"each-group-reads-everything":      groups,
		"a-record-goes-to-one-member":      owner,
		"poll-returns-at-most-its-limit":   limit,
		"poll-stops-when-the-context-ends": cancelled,
	}
}

// Topics must exist before the suite runs.
func Topics() []string { return slices.Collect(maps.Keys(cases())) }

func Run(t *testing.T, broker Broker) {
	t.Helper()
	for topic, test := range cases() {
		t.Run(topic, func(t *testing.T) {
			t.Parallel()
			test(t, broker, topic)
		})
	}
}

func order(t *testing.T, broker Broker, topic string) {
	t.Helper()
	broker.produce(t, topic, "a", "b", "c")
	consumer, leave := broker.Join(t, topic, "group")
	defer leave()
	records := read(t, consumer, 3)

	if values(records) != "abc" || records[0].Partition != records[2].Partition ||
		records[2].Offset != records[0].Offset+2 || records[0].Key != "chat" {
		t.Errorf("got %+v", records)
	}
}

func replay(t *testing.T, broker Broker, topic string) {
	t.Helper()
	broker.produce(t, topic, "a", "b", "c")
	first, leave := broker.Join(t, topic, "group")
	must(t, first.Commit(t.Context(), read(t, first, 1)))
	read(t, first, 2)
	leave()
	second, leave := broker.Join(t, topic, "group")
	defer leave()

	if got := values(read(t, second, 2)); got != "bc" {
		t.Errorf("replayed %q, want bc", got)
	}
}

func committed(t *testing.T, broker Broker, topic string) {
	t.Helper()
	broker.produce(t, topic, "a")
	first, leave := broker.Join(t, topic, "group")
	must(t, first.Commit(t.Context(), read(t, first, 1)))
	leave()
	broker.produce(t, topic, "b")
	second, leave := broker.Join(t, topic, "group")
	defer leave()

	if got := values(read(t, second, 1)); got != "b" {
		t.Errorf("got %q, want only b", got)
	}
}

func groups(t *testing.T, broker Broker, topic string) {
	t.Helper()
	broker.produce(t, topic, "a")
	for _, group := range []string{"first", "second"} {
		consumer, leave := broker.Join(t, topic, group)
		if got := values(read(t, consumer, 1)); got != "a" {
			t.Errorf("%s got %q, want a", group, got)
		}
		leave()
	}
}

// owner relies on both members being polled, since a real group rebalances while it polls.
func owner(t *testing.T, broker Broker, topic string) {
	t.Helper()
	first, leaveFirst := broker.Join(t, topic, "group")
	second, leaveSecond := broker.Join(t, topic, "group")
	defer leaveFirst()
	defer leaveSecond()
	broker.produce(t, topic, "a", "b", "c", "d")
	ctx, cancel := context.WithTimeout(t.Context(), 10*quiet)
	defer cancel()
	counts := make(chan int, 2)
	for _, consumer := range []bus.Consumer{first, second} {
		go func() {
			seen := 0
			for {
				records, err := consumer.Poll(ctx, 1)
				if err != nil {
					break
				}
				seen += len(records)
				must(t, consumer.Commit(ctx, records))
			}
			counts <- seen
		}()
	}

	if a, b := <-counts, <-counts; a+b != 4 {
		t.Errorf("members saw %d and %d, want four in total", a, b)
	}
}

func limit(t *testing.T, broker Broker, topic string) {
	t.Helper()
	broker.produce(t, topic, "a", "b", "c")
	consumer, leave := broker.Join(t, topic, "group")
	defer leave()
	records, err := consumer.Poll(t.Context(), 2)
	must(t, err)

	if len(records) == 0 || len(records) > 2 {
		t.Errorf("got %d records, want 1 or 2", len(records))
	}
}

func cancelled(t *testing.T, broker Broker, topic string) {
	t.Helper()
	consumer, leave := broker.Join(t, topic, "group")
	defer leave()
	ctx, cancel := context.WithTimeout(t.Context(), quiet)
	defer cancel()

	if records, err := consumer.Poll(ctx, 1); err == nil {
		t.Errorf("got %v, want an error", records)
	}
}

func (b Broker) produce(t *testing.T, topic string, values ...string) {
	t.Helper()
	for _, value := range values {
		if err := b.Produce(t.Context(), topic, "chat", []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
}

func read(t *testing.T, consumer bus.Consumer, count int) []bus.Record {
	t.Helper()
	var records []bus.Record
	for len(records) < count {
		page, err := consumer.Poll(t.Context(), count-len(records))
		if err != nil {
			t.Fatal(err)
		}
		records = append(records, page...)
	}

	return records
}

func values(records []bus.Record) string {
	var joined strings.Builder
	for _, record := range records {
		joined.Write(record.Value)
	}

	return joined.String()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Error(err)
	}
}
