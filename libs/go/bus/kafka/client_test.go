package kafka_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/bustest"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

func load(brokers ...string) kafka.Config {
	return kafka.LoadConfig(servicetest.Env(map[string]string{
		"KAFKA_BROKERS": strings.Join(brokers, ","),
	}))
}

func TestKafkaSettingsCanBeTuned(t *testing.T) {
	t.Parallel()
	got := kafka.LoadConfig(servicetest.Env(map[string]string{
		"KAFKA_BROKERS": "a:1", "KAFKA_PRODUCE_TIMEOUT": "7s", "KAFKA_SESSION_TIMEOUT": "8s",
	}))
	if got.ProduceTimeout != 7*time.Second || got.SessionTimeout != 8*time.Second {
		t.Errorf("got %+v", got)
	}
}

func TestTheClientKeepsTheBrokerContract(t *testing.T) {
	t.Parallel()
	cluster, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cluster.Close)
	keepsTheBrokerContract(t, cluster.ListenAddrs()...)
}

func TestRealKafkaKeepsTheBrokerContract(t *testing.T) {
	t.Parallel()
	keepsTheBrokerContract(t, servicetest.Real(t, "TEST_KAFKA_BROKERS"))
}

func createTopics(t *testing.T, brokers []string) {
	t.Helper()
	client, err := kgo.NewClient(kgo.SeedBrokers(brokers...))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	request := kmsg.NewPtrCreateTopicsRequest()
	for _, name := range bustest.Topics() {
		topic := kmsg.NewCreateTopicsRequestTopic()
		topic.Topic, topic.NumPartitions, topic.ReplicationFactor = name, partitions, 1
		request.Topics = append(request.Topics, topic)
	}
	response, err := request.RequestWith(t.Context(), client)
	if err != nil {
		t.Fatal(err)
	}
	for _, topic := range response.Topics {
		if err := kerr.ErrorForCode(topic.ErrorCode); err != nil {
			t.Fatalf("create %s: %v", topic.Topic, err)
		}
	}
}

func keepsTheBrokerContract(t *testing.T, brokers ...string) {
	t.Helper()
	createTopics(t, brokers)
	config := load(brokers...)
	producer, err := kafka.NewProducer(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	bustest.Run(t, bustest.Broker{
		Producer: producer,
		Join: func(t *testing.T, topic, group string) (bus.Consumer, func()) {
			t.Helper()
			consumer, err := kafka.NewConsumer(t.Context(), config, topic, group)
			if err != nil {
				t.Fatal(err)
			}

			return consumer, consumer.Close
		},
	})
}

func TestAnUnreachableBrokerFailsAtStartup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err := kafka.NewProducer(ctx, load("127.0.0.1:1"))

	if !errors.Is(err, fault.ErrBusUnavailable) {
		t.Errorf("err = %v, want unavailable", err)
	}
}
