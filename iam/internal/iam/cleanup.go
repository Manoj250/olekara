package iam

import (
	"context"
	"log/slog"
	"time"

	"github.com/Manoj250/olekara/libs/go/fault"
)

// CleanUp deletes rows that no longer mean anything, until the context ends.
func (s *Service) CleanUp(ctx context.Context) error {
	ticker := time.NewTicker(s.CleanupInterval)
	defer ticker.Stop()
	for {
		s.deleteStale(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *Service) deleteStale(ctx context.Context) {
	now := s.now()
	// One window is spared, because another copy's clock may still be in it.
	oldest := now.Truncate(s.LoginWindow).Add(-s.LoginWindow)
	s.drain(ctx, func() (int, error) { return s.Store.DeleteExpired(ctx, now, s.CleanupBatch) })
	s.drain(ctx, func() (int, error) { return s.Store.ForgetLogins(ctx, oldest, s.CleanupBatch) })
}

func (s *Service) drain(ctx context.Context, remove func() (int, error)) {
	for {
		removed, err := remove()
		if err != nil && ctx.Err() == nil {
			s.Log.LogAttrs(ctx, slog.LevelWarn, "cleanup failed, the next run tries again",
				slog.String("code", fault.From(err).Code), slog.String("cause", err.Error()))
		}
		if err != nil || removed < s.CleanupBatch {
			return
		}
	}
}
