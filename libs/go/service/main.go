package service

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

type Run func(ctx context.Context, env *Env, log *slog.Logger) error

// Main runs one service until it fails or is told to stop.
func Main(name string, run Run) {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(slog.String("component", name))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, NewEnv(os.LookupEnv), log)
	stop()
	if err != nil {
		log.ErrorContext(ctx, "stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}
