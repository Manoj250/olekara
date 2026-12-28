package main

import (
	"context"
	"time"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/postgres"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/service"
)

const (
	// The largest body is a batch of 1000 session ids, at 39 bytes each.
	maxBody = 1 << 16

	storeMemory   = "memory"
	storePostgres = "postgres"
)

type settings struct {
	address         string
	internalAddress string
	requestTimeout  time.Duration
	serviceKey      string
	store           string
	postgres        postgres.Config
	redis           redis.Config
	iam             iam.Config
}

func load(env *service.Env) settings {
	loaded := settings{
		address:         env.Text("ADDRESS", ":8080"),
		internalAddress: env.Text("INTERNAL_ADDRESS", ":8081"),
		requestTimeout:  httpserver.LoadTimeout(env),
		serviceKey:      env.Text("SERVICE_API_KEY", ""),
		store:           env.Text("IDENTITY_STORE", storePostgres),
		redis:           redis.LoadConfig(env),
		iam: iam.Config{
			SessionTTL:      env.Duration("SESSION_TTL", 30*24*time.Hour), // NIST SP 800-63B-4 AAL1.
			LoginAttempts:   env.Number("LOGIN_ATTEMPTS", 10),
			LoginWindow:     env.Duration("LOGIN_WINDOW", 15*time.Minute),
			CleanupInterval: env.Duration("CLEANUP_INTERVAL", time.Hour),
			CleanupBatch:    env.Number("CLEANUP_BATCH", 1000),
			HashMemoryKiB:   19 * 1024, // OWASP's Argon2id minimum, with two passes.
			HashPasses:      2,
			HashParallelism: env.Number("HASH_PARALLELISM", 8), // 152 MB at most.
			ChatKinds:       kinds(env, "CHAT_KINDS", "direct,group,broadcast"),
		},
	}
	switch loaded.store {
	case storePostgres:
		loaded.postgres = postgres.LoadConfig(env)
	case storeMemory:
	default:
		env.Fail("IDENTITY_STORE", "must be postgres or memory")
	}

	return loaded
}

func (s settings) openStore(ctx context.Context) (iam.Store, func(), error) {
	if s.store == storeMemory {
		return postgres.NewMemory(), func() {}, nil
	}
	store, err := postgres.Connect(ctx, s.postgres)
	if err != nil {
		return nil, nil, err
	}

	return store, store.Close, nil
}

func kinds(env *service.Env, name, fallback string) []iam.Kind {
	var allowed []iam.Kind
	for _, text := range env.List(name, fallback) {
		switch kind := iam.Kind(text); kind {
		case iam.KindDirect, iam.KindGroup, iam.KindBroadcast:
			allowed = append(allowed, kind)
		default:
			env.Fail(name, "names an unknown kind")
		}
	}

	return allowed
}
