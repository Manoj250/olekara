// Package limit counts what each user does in a fixed window, on this process only.
package limit

import (
	"sync"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/clock"
	"github.com/Manoj250/olekara/libs/go/fault"
)

type Config struct {
	Allowed int
	Window  time.Duration
}

type Limiter struct {
	config Config
	clock  clock.Clock

	mu    sync.Mutex
	ends  time.Time
	taken map[uuid.UUID]int
}

func New(config Config, clock clock.Clock) *Limiter {
	return &Limiter{config: config, clock: clock}
}

func (l *Limiter) Take(userID uuid.UUID) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now := l.clock.Now(); !now.Before(l.ends) {
		l.ends, l.taken = now.Add(l.config.Window), map[uuid.UUID]int{}
	}
	l.taken[userID]++
	if l.taken[userID] > l.config.Allowed {
		return fault.ErrRequestLimited
	}

	return nil
}
