package scylla

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/gocql/gocql"
	"golang.org/x/sync/errgroup"

	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service"
)

const startTimeout = 10 * time.Second

type Config struct {
	Hosts       []string
	Keyspace    string
	Datacenter  string
	Parallelism int
	Timeout     time.Duration
}

func LoadConfig(env *service.Env) Config {
	return Config{
		Hosts: env.List("SCYLLA_HOSTS", ""), Keyspace: env.Text("SCYLLA_KEYSPACE", "chat"),
		Datacenter:  env.Text("SCYLLA_DATACENTER", ""),
		Parallelism: env.Number("SCYLLA_PARALLELISM", 32), // Per call; a guess.
		// Healthy reads take a few milliseconds.
		Timeout: env.Duration("SCYLLA_TIMEOUT", 2*time.Second),
	}
}

type Store struct {
	session     *gocql.Session
	parallelism int
}

func Connect(config Config) (*Store, error) {
	cluster := gocql.NewCluster(config.Hosts...)
	cluster.Keyspace, cluster.Consistency = config.Keyspace, gocql.LocalQuorum
	cluster.ConnectTimeout, cluster.Timeout = startTimeout, config.Timeout
	cluster.ReadTimeout, cluster.WriteTimeout = config.Timeout, config.Timeout
	cluster.PoolConfig.HostSelectionPolicy = gocql.TokenAwareHostPolicy(
		gocql.DCAwareRoundRobinPolicy(config.Datacenter))
	session, err := cluster.CreateSession()
	if err != nil {
		return nil, fault.ErrStoreTimeout.Wrap(err)
	}

	return &Store{session, config.Parallelism}, nil
}

func (s *Store) Close() { s.session.Close() }

// typed keeps a mistake in our own CQL apart from an outage, which is worth retrying.
func typed(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err() //nolint:wrapcheck // callers test for context.Canceled
	}
	if refused, ok := errors.AsType[gocql.RequestError](err); ok {
		switch refused.Code() {
		case gocql.ErrCodeSyntax, gocql.ErrCodeInvalid, gocql.ErrCodeUnauthorized,
			gocql.ErrCodeConfig, gocql.ErrCodeCredentials:
			return fmt.Errorf("query refused: %w", err)
		}
	}

	return fault.ErrStoreTimeout.Wrap(err)
}

// each writes rows one by one but in parallel, straight to the shard that owns each.
func each[T any](
	ctx context.Context, s *Store, items []T, run func(context.Context, int, T) error,
) error {
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(s.parallelism)
	for i, item := range items {
		group.Go(func() error { return run(ctx, i, item) })
	}

	return group.Wait() //nolint:wrapcheck // our own error, passed through
}

// lookup returns only the keys that have a value.
func lookup(
	ctx context.Context, s *Store, statement string, ids []uuid.UUID,
	keys func(uuid.UUID) []any,
) (map[uuid.UUID]int64, error) {
	values, present := make([]int64, len(ids)), make([]bool, len(ids))
	err := each(ctx, s, ids, func(ctx context.Context, i int, id uuid.UUID) error {
		var err error
		present[i], err = s.find(ctx, statement, keys(id), &values[i])

		return err
	})
	found := map[uuid.UUID]int64{}
	for i, id := range ids {
		if present[i] {
			found[id] = values[i]
		}
	}

	return found, err
}

func (s *Store) Heads(ctx context.Context, chatIDs []uuid.UUID) (map[uuid.UUID]int64, error) {
	const statement = `SELECT last_seq FROM chat_heads WHERE chat_id = ?`

	return lookup(ctx, s, statement, chatIDs, func(chatID uuid.UUID) []any {
		return []any{gocql.UUID(chatID)}
	})
}

func (s *Store) FindSeqs(
	ctx context.Context, chatID uuid.UUID, msgIDs []uuid.UUID,
) (map[uuid.UUID]int64, error) {
	const statement = `SELECT seq FROM message_ids WHERE chat_id = ? AND msg_id = ?`

	return lookup(ctx, s, statement, msgIDs, func(msgID uuid.UUID) []any {
		return []any{gocql.UUID(chatID), gocql.UUID(msgID)}
	})
}

// RaiseHead cannot lower the head: the highest timestamp wins, and seq is the timestamp.
func (s *Store) RaiseHead(ctx context.Context, chatID uuid.UUID, seq int64) error {
	const statement = `UPDATE chat_heads USING TIMESTAMP ? SET last_seq = ? WHERE chat_id = ?`

	return s.exec(ctx, statement, seq, seq, gocql.UUID(chatID))
}

func (s *Store) exec(ctx context.Context, statement string, values ...any) error {
	err := s.session.Query(statement, values...).WithContext(ctx).Idempotent(true).Exec()

	return typed(ctx, err)
}

// find reads one row, and returns false when there is none.
func (s *Store) find(
	ctx context.Context, statement string, keys []any, into ...any,
) (bool, error) {
	err := s.session.Query(statement, keys...).WithContext(ctx).Idempotent(true).Scan(into...)
	if errors.Is(err, gocql.ErrNotFound) {
		return false, nil
	}

	return err == nil, typed(ctx, err)
}
