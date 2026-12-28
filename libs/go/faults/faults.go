// Package faults is the shared base of the in-memory adapters: one lock, and failures on demand.
package faults

import (
	"context"
	"sync"
)

type Guard struct {
	mu     sync.Mutex
	queued map[string][]error
}

// Fail makes the next calls to an operation return these errors, in order. A nil lets one pass.
func (g *Guard) Fail(operation string, errs ...error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.queued == nil {
		g.queued = map[string][]error{}
	}
	g.queued[operation] = append(g.queued[operation], errs...)
}

func (g *Guard) Run(ctx context.Context, operation string, body func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err //nolint:wrapcheck // callers test for context.Canceled
	}
	if queued := g.queued[operation]; len(queued) > 0 {
		g.queued[operation] = queued[1:]
		if queued[0] != nil {
			return queued[0]
		}
	}

	return body()
}

// Always runs a step that has no operation name and so cannot be made to fail.
func (g *Guard) Always(body func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	body()
}
