// Package iam owns accounts, device sessions, and who may do what in a chat.
package iam

import (
	"context"
	"log/slog"
	"slices"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/events"
	"github.com/Manoj250/olekara/libs/go/fanout"
	"github.com/Manoj250/olekara/libs/go/fault"
)

type Config struct {
	SessionTTL      time.Duration
	LoginAttempts   int
	LoginWindow     time.Duration
	CleanupInterval time.Duration
	CleanupBatch    int
	HashMemoryKiB   uint32
	HashPasses      uint32
	HashParallelism int
	ChatKinds       []Kind
}

type Deps struct {
	Store  Store
	Fanout fanout.Publisher
	Clock  clock.Clock
	Log    *slog.Logger
}

type Service struct {
	Config
	Deps

	passwords *passwords
}

func New(config Config, deps Deps) *Service {
	return &Service{config, deps, newPasswords(config)}
}

func (s *Service) now() time.Time { return s.Clock.Now().UTC() }

func (s *Service) allows(kind Kind) bool { return slices.Contains(s.ChatKinds, kind) }

func (s *Service) announceRevoked(ctx context.Context, userID uuid.UUID, sessions ...uuid.UUID) {
	for _, session := range sessions {
		revoked := &events.SessionRevoked{SessionId: session.String()}
		s.announce(ctx, userID, &events.ControlEvent{
			Event: &events.ControlEvent_SessionRevoked{SessionRevoked: revoked},
		})
	}
}

func (s *Service) announceAccess(ctx context.Context, chatID uuid.UUID, users ...uuid.UUID) {
	changed := &events.AccessChanged{ChatId: chatID.String()}
	for _, userID := range users {
		s.announce(ctx, userID, &events.ControlEvent{
			Event: &events.ControlEvent_AccessChanged{AccessChanged: changed},
		})
	}
}

// announce does not fail the call: the change is saved, and pods re-check on their own.
func (s *Service) announce(ctx context.Context, userID uuid.UUID, event *events.ControlEvent) {
	err := fanout.Send(ctx, s.Fanout, fanout.ControlChannel(userID), chat.Marshal(event))
	if err != nil {
		s.Log.LogAttrs(ctx, slog.LevelWarn, "control event lost, pods will re-check",
			slog.String("code", fault.From(err).Code), slog.String("user_id", userID.String()))
	}
}
