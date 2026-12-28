package iamtest

import (
	"log/slog"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam"
	"github.com/Manoj250/olekara/iam/internal/postgres"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/httpserver"
	"github.com/Manoj250/olekara/libs/go/httpserver/apitest"
	iamclient "github.com/Manoj250/olekara/libs/go/iamclient"
)

const (
	Password   = "correct horse battery"
	ServiceKey = "test-service-key"

	CleanupInterval = time.Minute

	maxBody = 1 << 16
)

// IAM is the real service on in-memory adapters, reached the way other services reach it.
type IAM struct {
	Service  *iam.Service
	Store    *postgres.Memory
	Redis    *redis.Memory
	Clock    *clock.Manual
	Public   http.Handler
	Internal http.Handler
	Client   *iamclient.Client
}

func Start(t *testing.T) *IAM {
	t.Helper()
	s := &IAM{
		Store: postgres.NewMemory(), Redis: redis.NewMemory(),
		Clock: clock.NewManual(time.UnixMilli(1_800_000_000_000)),
	}
	s.Service = iam.New(iam.Config{
		SessionTTL: 24 * time.Hour, LoginAttempts: 5, LoginWindow: time.Hour,
		CleanupInterval: CleanupInterval, CleanupBatch: 2,
		HashMemoryKiB: 8, HashPasses: 1, HashParallelism: 2,
		ChatKinds: []iam.Kind{iam.KindDirect, iam.KindGroup, iam.KindBroadcast},
	}, iam.Deps{
		Store: s.Store, Fanout: s.Redis, Clock: s.Clock, Log: slog.New(slog.DiscardHandler),
	})
	options := httpserver.NewOptions(maxBody, slog.New(slog.DiscardHandler), nil)
	s.Public = iam.NewPublicHandler(s.Service, options)
	s.Internal = iam.NewInternalHandler(s.Service, ServiceKey, options)
	s.Client = iamclient.New(iamclient.Config{
		URL: "http://iam", Key: ServiceKey, Timeout: time.Second,
		MemberTTL: time.Minute, MemberPages: 10,
	}, apitest.Transport{Handler: s.Internal}, s.Clock)

	return s
}

// LogIn creates a user and returns a token for them.
func (s *IAM) LogIn(t *testing.T, username string) (string, uuid.UUID) {
	t.Helper()
	user, err := s.Service.SignUp(t.Context(), username, Password)
	must(t, err)
	token, _, err := s.Service.LogIn(t.Context(), iam.Login{
		Username: username, Password: Password, DeviceID: uuid.NewV7(), DeviceName: "phone",
	})
	must(t, err)

	return token, user.ID
}

func (s *IAM) Chat(t *testing.T, kind iam.Kind, creator uuid.UUID, others ...uuid.UUID) uuid.UUID {
	t.Helper()
	request := iam.NewChat{Kind: kind, Members: others}
	chat, _, err := s.Service.CreateChat(t.Context(), creator, request)
	must(t, err)

	return chat.ID
}

// Group makes a group of new users, who never log in.
func (s *IAM) Group(t *testing.T, size int) (uuid.UUID, []uuid.UUID) {
	t.Helper()
	users := make([]uuid.UUID, size)
	for i := range users {
		users[i] = uuid.NewV7()
		user := iam.User{ID: users[i], Username: users[i].String()}
		must(t, s.Store.CreateUser(t.Context(), user))
	}

	return s.Chat(t, iam.KindGroup, users[0], users[1:]...), users
}
