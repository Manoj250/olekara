package main

import (
	"context"
	"log/slog"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/libs/go/ops"
	"github.com/Manoj250/olekara/libs/go/service"
	"github.com/Manoj250/olekara/receipt-writer/internal/receipts"
)

const name = "receipt-writer"

func main() { service.Main(name, run) }

func run(ctx context.Context, env *service.Env, log *slog.Logger) error {
	kafkaConfig, redisConfig := kafka.LoadConfig(env), redis.LoadConfig(env)
	scyllaConfig, iamConfig := scylla.LoadConfig(env), iamclient.LoadConfig(env)
	config := receipts.Config{
		PollLimit:   env.Number("POLL_LIMIT", 5000), // About 1 MB of receipts.
		Parallelism: env.Number("PARALLELISM", 16),  // Chats at once; a guess.
		TickMembers: chat.LoadTickMembers(env),
	}
	monitor := ops.New(env, log)
	if err := env.Err(); err != nil {
		return err
	}
	store, err := scylla.Connect(scyllaConfig)
	if err != nil {
		return err
	}
	defer store.Close()
	publisher, err := redis.NewPublisher(redisConfig)
	if err != nil {
		return err
	}
	defer publisher.Close()
	consumer, err := kafka.NewConsumer(ctx, kafkaConfig, bus.TopicReceipts, name)
	if err != nil {
		return err
	}
	defer consumer.Close()

	worker := receipts.New(config, receipts.Deps{
		Bus:        bus.Measure(consumer, bus.TopicReceipts, monitor.Registry),
		Watermarks: store, Messages: store, Fanout: publisher, Log: monitor.Log,
		Members: iamclient.New(iamConfig, iamclient.Transport(), clock.System{}),
	})

	return monitor.Serve(ctx, worker.Run)
}
