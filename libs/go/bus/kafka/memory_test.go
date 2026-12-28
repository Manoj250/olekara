package kafka_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/bustest"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
)

const (
	topic      = "messages"
	partitions = 4
)

func produce(t *testing.T, broker *kafka.Memory, values ...string) {
	t.Helper()
	for _, value := range values {
		if err := broker.Produce(t.Context(), topic, "chat", []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
}

func poll(t *testing.T, consumer bus.Consumer, limit int) []bus.Record {
	t.Helper()
	records, err := consumer.Poll(t.Context(), limit)
	if err != nil {
		t.Fatal(err)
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

func TestMemoryKeepsTheBrokerContract(t *testing.T) {
	t.Parallel()
	broker := kafka.NewMemory(partitions)
	bustest.Run(t, bustest.Broker{
		Producer: broker,
		Join: func(_ *testing.T, topic, group string) (bus.Consumer, func()) {
			member := broker.Join(topic, group)

			return member, member.Leave
		},
	})
}

func TestAFormerOwnerCannotCommit(t *testing.T) {
	t.Parallel()
	broker := kafka.NewMemory(1)
	produce(t, broker, "a")
	former := broker.Join(topic, "group")
	records := poll(t, former, 1)
	former.Leave()

	if err := former.Commit(t.Context(), records); !errors.Is(err, kafka.ErrNotOwner) {
		t.Errorf("err = %v, want ErrNotOwner", err)
	}
}

func TestPollWaitsForTheFirstRecord(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		broker := kafka.NewMemory(partitions)
		consumer := broker.Join(topic, "group")
		got := make(chan string, 1)
		go func() {
			records, err := consumer.Poll(t.Context(), 10)
			if err != nil {
				t.Error(err)
			}
			got <- values(records)
		}()
		synctest.Wait()
		produce(t, broker, "late")

		if value := <-got; value != "late" {
			t.Errorf("got %q, want late", value)
		}
	})
}
