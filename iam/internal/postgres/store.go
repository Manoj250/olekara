package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/postgres/queries"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service"
)

type Config struct {
	URL     string
	Timeout time.Duration
}

func LoadConfig(env *service.Env) Config {
	return Config{
		URL: env.Text("DATABASE_URL", ""),
		// Every query here is a primary-key lookup or a short page.
		Timeout: env.Duration("DATABASE_TIMEOUT", 3*time.Second),
	}
}

type Store struct {
	*queries.Queries

	pool *pgxpool.Pool
}

func Connect(ctx context.Context, config Config) (*Store, error) {
	settings, err := pgxpool.ParseConfig(config.URL)
	if err != nil {
		return nil, fmt.Errorf("%w: DATABASE_URL is not valid", service.ErrConfig)
	}
	// The server stops a slow query itself, so a lost connection cannot leave it running.
	limit := strconv.FormatInt(config.Timeout.Milliseconds(), 10)
	settings.ConnConfig.RuntimeParams["statement_timeout"] = limit
	settings.AfterConnect = func(_ context.Context, conn *pgx.Conn) error {
		RegisterTypes(conn.TypeMap())

		return nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, settings)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()

		return nil, fault.ErrStoreTimeout.Wrap(err)
	}

	return &Store{queries.New(pool), pool}, nil
}

// RegisterTypes makes times come back in UTC, as they went in.
func RegisterTypes(types *pgtype.Map) {
	codec := &pgtype.TimestamptzCodec{ScanLocation: time.UTC}
	types.RegisterType(&pgtype.Type{
		Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: codec,
	})
}

func (s *Store) Close() { s.pool.Close() }

// typed marks what is worth retrying; a mistake in our own SQL is not.
func typed(err error) error {
	if err == nil {
		return nil
	}
	if known, ok := errors.AsType[*fault.Error](err); ok {
		return known
	}
	if errors.Is(err, context.Canceled) {
		return err
	}
	refused, ok := errors.AsType[*pgconn.PgError](err)
	if ok && !temporary(refused.Code) {
		return fmt.Errorf("query refused: %w", err)
	}

	return fault.ErrStoreTimeout.Wrap(err)
}

// See https://www.postgresql.org/docs/18/errcodes-appendix.html
func temporary(code string) bool {
	switch code[:2] {
	case "08", // Connection.
		"40", // Rollback, such as a deadlock.
		"53", // Out of resources.
		"57": // Cancelled or shutting down.
		return true
	}

	return false
}

// orMissing turns an empty result into the fault that means "no such thing".
func orMissing(err error, missing *fault.Error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return missing
	}

	return typed(err)
}

// pageOf cuts the one extra row that shows whether more follow.
func pageOf[Row, T any](rows []Row, err error, limit int, as func(Row) T) ([]T, bool, error) {
	shown := rows[:min(limit, len(rows))]

	return each(shown, as), len(rows) > limit, typed(err)
}

func each[Row, T any](rows []Row, as func(Row) T) []T {
	converted := make([]T, len(rows))
	for i, row := range rows {
		converted[i] = as(row)
	}

	return converted
}

func pageSize(page iam.Page) int32 {
	return int32(page.Limit) + 1 //nolint:gosec // the API caps it at 1000
}

func (s *Store) CreateUser(ctx context.Context, user iam.User) error {
	return s.transact(ctx, func(tx *queries.Queries) error {
		created, err := tx.InsertUsername(ctx, queries.InsertUsernameParams{
			Username: user.Username, UserID: user.ID, PasswordHash: user.PasswordHash,
		})
		if err == nil && created == 0 {
			return fault.ErrUsernameTaken
		}
		if err != nil {
			return err
		}

		return tx.InsertUser(ctx, user.ID)
	})
}

func (s *Store) UserByName(ctx context.Context, username string) (iam.User, error) {
	row, err := s.Queries.UserByName(ctx, username)

	return iam.User{ID: row.UserID, Username: row.Username, PasswordHash: row.PasswordHash},
		orMissing(err, fault.ErrUserNotFound)
}

func (s *Store) CountLogin(
	ctx context.Context, username string, window time.Time,
) (int, error) {
	count, err := s.Queries.CountLogin(ctx, queries.CountLoginParams{
		Username: username, WindowStart: window,
	})

	return int(count), typed(err)
}

func (s *Store) ForgetLogins(ctx context.Context, before time.Time, limit int) (int, error) {
	old, err := s.OldLogins(ctx, queries.OldLoginsParams{
		Before: before, Batch: int64(limit),
	})
	if err != nil {
		return 0, typed(err)
	}
	// The time is checked again, because a login may have started a new window since.
	err = s.DeleteOldLogins(ctx, queries.DeleteOldLoginsParams{Usernames: old, Before: before})

	return len(old), typed(err)
}

func (s *Store) Block(ctx context.Context, userID, otherID uuid.UUID) error {
	if err := knownUsers(ctx, s.Queries, []uuid.UUID{otherID}); err != nil {
		return err
	}

	return typed(s.InsertBlock(ctx, queries.InsertBlockParams{
		UserID: userID, BlockedID: otherID,
	}))
}

func (s *Store) Unblock(ctx context.Context, userID, otherID uuid.UUID) error {
	return typed(s.DeleteBlock(ctx, queries.DeleteBlockParams{
		UserID: userID, BlockedID: otherID,
	}))
}

func (s *Store) Blocks(
	ctx context.Context, userID uuid.UUID, after iam.Page,
) ([]uuid.UUID, bool, error) {
	rows, err := s.Queries.Blocks(ctx, queries.BlocksParams{
		UserID: userID, After: after.After, PageSize: pageSize(after),
	})

	return pageOf(rows, err, after.Limit, func(blocked uuid.UUID) uuid.UUID { return blocked })
}

func (s *Store) transact(ctx context.Context, change func(*queries.Queries) error) error {
	return typed(pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return change(s.WithTx(tx))
	}))
}

func knownUsers(ctx context.Context, tx *queries.Queries, users []uuid.UUID) error {
	distinct := map[uuid.UUID]bool{}
	for _, user := range users {
		distinct[user] = true
	}
	known, err := tx.CountUsers(ctx, users)
	if err != nil {
		return typed(err)
	}
	if int(known) != len(distinct) {
		return fault.ErrUserNotFound
	}

	return nil
}
