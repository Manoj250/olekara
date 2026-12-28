package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/Manoj250/olekara/api-gateway/internal/gateway"
	"github.com/Manoj250/olekara/api-gateway/internal/limit"
	"github.com/Manoj250/olekara/libs/go/bus/kafka"
	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/iamclient"
	"github.com/Manoj250/olekara/libs/go/ops"
	"github.com/Manoj250/olekara/libs/go/service"
)

// A 64 KiB payload in base64, plus the JSON around it.
const maxBody = 1 << 17

func main() { service.Main("api-gateway", run) }

func run(ctx context.Context, env *service.Env, log *slog.Logger) error {
	kafkaConfig, scyllaConfig := kafka.LoadConfig(env), scylla.LoadConfig(env)
	iamConfig, address := iamclient.LoadConfig(env), env.Text("ADDRESS", ":8080")
	window := env.Duration("LIMIT_WINDOW", 10*time.Second)
	config := gateway.Config{
		TickMembers: chat.LoadTickMembers(env),
		Parallelism: env.Number("PARALLELISM", 16), // Per inbox request; a guess.
		// Five a second outpaces any typist.
		Sends: limit.Config{Allowed: env.Number("SENDS_PER_WINDOW", 50), Window: window},
		// Keeps a stream with many senders readable.
		BroadcastSends: limit.Config{
			Allowed: env.Number("BROADCAST_SENDS_PER_WINDOW", 1), Window: window,
		},
	}
	timeout := httpserver.LoadTimeout(env)
	monitor := ops.New(env, log)
	if err := env.Err(); err != nil {
		return err
	}
	store, err := scylla.Connect(scyllaConfig)
	if err != nil {
		return err
	}
	defer store.Close()
	producer, err := kafka.NewProducer(ctx, kafkaConfig)
	if err != nil {
		return err
	}
	defer producer.Close()
	handler := gateway.NewHandler(config, gateway.Deps{
		Messages: store, Watermarks: store, Producer: producer, Clock: clock.System{},
		IAM: iamclient.New(iamConfig, iamclient.Transport(), clock.System{}),
	}, httpserver.NewOptions(maxBody, monitor.Log, monitor.Registry))

	return monitor.Serve(ctx, func(ctx context.Context) error {
		return httpserver.Run(ctx, address, timeout, handler)
	})
}
