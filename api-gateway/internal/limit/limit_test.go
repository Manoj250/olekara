package limit_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/api-gateway/internal/limit"
	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func TestSimultaneousRequestsNeverExceedTheAllowance(t *testing.T) {
	t.Parallel()
	limiter := limit.New(
		limit.Config{Allowed: 50, Window: time.Second}, clock.NewManual(time.UnixMilli(0)))
	user := uuid.NewV7()
	var passed atomic.Int32
	var requests sync.WaitGroup
	for range 200 {
		requests.Go(func() {
			if err := limiter.Take(user); err == nil {
				passed.Add(1)
			} else if !errors.Is(err, fault.ErrRequestLimited) {
				t.Errorf("got %v", err)
			}
		})
	}
	requests.Wait()

	if passed.Load() != 50 {
		t.Errorf("%d passed, want 50", passed.Load())
	}
}
