package main

import (
	"context"
	"log/slog"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/ops"
	"github.com/Manoj250/olekara/libs/go/service"
)

func main() { service.Main("iam", run) }

func run(ctx context.Context, env *service.Env, log *slog.Logger) error {
	settings, monitor := load(env), ops.New(env, log)
	if err := env.Err(); err != nil {
		return err
	}
	store, closeStore, err := settings.openStore(ctx)
	if err != nil {
		return err
	}
	defer closeStore()
	publisher, err := redis.NewPublisher(settings.redis)
	if err != nil {
		return err
	}
	defer publisher.Close()
	users := iam.New(settings.iam, iam.Deps{
		Store: store, Fanout: publisher, Clock: clock.System{}, Log: monitor.Log,
	})
	options := httpserver.NewOptions(maxBody, monitor.Log, monitor.Registry)
	public := iam.NewPublicHandler(users, options)
	internal := iam.NewInternalHandler(users, settings.serviceKey, options)

	return monitor.Serve(ctx, users.CleanUp,
		func(ctx context.Context) error {
			return httpserver.Run(ctx, settings.address, settings.requestTimeout, public)
		},
		func(ctx context.Context) error {
			return httpserver.Run(ctx, settings.internalAddress, settings.requestTimeout, internal)
		})
}
