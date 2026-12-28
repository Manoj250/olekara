package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/libs/go/ops"
	"github.com/Manoj250/olekara/libs/go/service"
	"github.com/Manoj250/olekara/message-writer/internal/writer"
)

const name = "message-writer"

func main() { service.Main(name, run) }

func run(ctx context.Context, env *service.Env, log *slog.Logger) error {
	kafkaConfig, redisConfig := kafka.LoadConfig(env), redis.LoadConfig(env)
	scyllaConfig, iamConfig := scylla.LoadConfig(env), iamclient.LoadConfig(env)
	config := writer.Config{
		PollLimit:   env.Number("POLL_LIMIT", 500),   // 32 MB at most, with 64 KiB payloads.
		Parallelism: env.Number("PARALLELISM", 16),   // Chats at once; a guess.
		MemberPage:  env.Number("MEMBER_PAGE", 1000), // The most iam's API allows.
	}
	topics := loadTopics(env)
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
	iam := iamclient.New(iamConfig, iamclient.Transport(), clock.System{})
	workers := make([]func(context.Context) error, len(topics))
	for i, topic := range topics {
		consumer, err := kafka.NewConsumer(ctx, kafkaConfig, topic, name+"-"+topic)
		if err != nil {
			return err
		}
		defer consumer.Close()
		workers[i] = writer.New(config, writer.Deps{
			Bus:   bus.Measure(consumer, topic, monitor.Registry),
			Store: store, Fanout: publisher, Log: monitor.Log, Members: notified(topic, iam),
		}).Run
	}

	return monitor.Serve(ctx, workers...)
}

// loadTopics gives each topic its own loop, so a busy broadcast cannot delay groups.
func loadTopics(env *service.Env) []string {
	topics := env.List("TOPICS", bus.TopicMessages+","+bus.TopicBroadcast)
	for i, topic := range topics {
		if topic != bus.TopicMessages && topic != bus.TopicBroadcast {
			env.Fail("TOPICS", "names an unknown topic")
		}
		if slices.Contains(topics[:i], topic) {
			env.Fail("TOPICS", "names a topic twice")
		}
	}

	return topics
}

func notified(topic string, members chat.Members) chat.Members {
	if topic == bus.TopicBroadcast {
		return writer.Nobody{}
	}

	return members
}
