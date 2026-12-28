package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Manoj250/olekara/libs/go/service"
)

const (
	headerTimeout   = 5 * time.Second
	idleTimeout     = 2 * time.Minute
	shutdownTimeout = 10 * time.Second
)

// LoadTimeout allows for a 100 KB body on a slow phone connection.
func LoadTimeout(env *service.Env) time.Duration {
	return env.Duration("REQUEST_TIMEOUT", 15*time.Second)
}

// Run serves until the context ends, then lets open requests finish.
func Run(ctx context.Context, address string, timeout time.Duration, handler http.Handler) error {
	server := &http.Server{
		Addr: address, Handler: handler, ReadHeaderTimeout: headerTimeout,
		ReadTimeout: timeout, WriteTimeout: timeout, IdleTimeout: idleTimeout,
	}
	group, stopped := errgroup.WithContext(ctx)
	group.Go(func() error {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("listen: %w", err)
		}

		return nil
	})
	group.Go(func() error {
		<-stopped.Done()
		drain, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()

		return server.Shutdown(drain)
	})

	return group.Wait() //nolint:wrapcheck // already names the address
}
