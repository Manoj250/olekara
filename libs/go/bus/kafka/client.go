package kafka

import (
	"context"
	"fmt"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service"
)

const startTimeout = 10 * time.Second

type Config struct {
	Brokers        []string
	ProduceTimeout time.Duration
	SessionTimeout time.Duration
}

func LoadConfig(env *service.Env) Config {
	return Config{
		Brokers: env.List("KAFKA_BROKERS", ""),
		// Must be shorter than REQUEST_TIMEOUT, or the sender never hears of the failure.
		ProduceTimeout: env.Duration("KAFKA_PRODUCE_TIMEOUT", 5*time.Second),
		// A crashed writer's chats wait this long; Kafka's 45 s default is for flaky networks.
		SessionTimeout: env.Duration("KAFKA_SESSION_TIMEOUT", 10*time.Second),
	}
}

type Producer struct{ client *kgo.Client }

// NewProducer relies on two defaults: acks=all, and Kafka's murmur2 partitioner.
func NewProducer(ctx context.Context, config Config) (*Producer, error) {
	client, err := connect(ctx, config, kgo.RecordDeliveryTimeout(config.ProduceTimeout))

	return &Producer{client}, err
}

func (p *Producer) Close() { p.client.Close() }

// Produce may fail after the write landed; reusing the msg_id makes a retry safe.
func (p *Producer) Produce(ctx context.Context, topic, key string, value []byte) error {
	record := &kgo.Record{Topic: topic, Key: []byte(key), Value: value}
	if err := p.client.ProduceSync(ctx, record).FirstErr(); err != nil {
		return fault.ErrBusUnavailable.Wrap(err)
	}

	return nil
}

type Consumer struct{ client *kgo.Client }

// NewConsumer blocks rebalances between poll and commit, so a partition has one writer.
func NewConsumer(ctx context.Context, config Config, topic, group string) (*Consumer, error) {
	client, err := connect(ctx, config,
		kgo.ConsumeTopics(topic), kgo.ConsumerGroup(group), kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(), kgo.SessionTimeout(config.SessionTimeout),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))

	return &Consumer{client}, err
}

func (c *Consumer) Close() {
	c.client.AllowRebalance()
	c.client.Close()
}

func (c *Consumer) Poll(ctx context.Context, limit int) ([]bus.Record, error) {
	c.client.AllowRebalance()
	var fetched kgo.Fetches
	for fetched.Empty() {
		fetched = c.client.PollRecords(ctx, limit)
		if err := fetched.Err(); err != nil {
			return nil, fault.ErrBusUnavailable.Wrap(err)
		}
	}
	records := make([]bus.Record, 0, fetched.NumRecords())
	fetched.EachRecord(func(record *kgo.Record) {
		records = append(records, bus.Record{
			Topic: record.Topic, Partition: int(record.Partition), Offset: record.Offset,
			Key: string(record.Key), Value: record.Value,
		})
	})

	return records, nil
}

func (c *Consumer) Commit(ctx context.Context, records []bus.Record) error {
	commits := make([]*kgo.Record, len(records))
	for i, record := range records {
		commits[i] = &kgo.Record{
			Topic: record.Topic, Partition: int32(record.Partition), //nolint:gosec // came as int32
			Offset: record.Offset, LeaderEpoch: -1, // Unknown.
		}
	}
	if err := c.client.CommitRecords(ctx, commits...); err != nil {
		return fault.ErrBusUnavailable.Wrap(err)
	}

	return nil
}

func connect(ctx context.Context, config Config, options ...kgo.Opt) (*kgo.Client, error) {
	client, err := kgo.NewClient(append(options, kgo.SeedBrokers(config.Brokers...))...)
	if err != nil {
		return nil, fmt.Errorf("configure kafka: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		client.Close()

		return nil, fault.ErrBusUnavailable.Wrap(err)
	}

	return client, nil
}
