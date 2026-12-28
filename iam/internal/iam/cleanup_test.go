package iam_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/Manoj250/olekara/iam/internal/iam/iamtest"
	"github.com/Manoj250/olekara/libs/go/fault"
)

// cleaning runs the test beside the cleanup, which has just finished its first run.
func cleaning(t *testing.T, test func(w *world, nextRun func())) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		w := newWorld(t)
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		done := make(chan error, 1)
		go func() { done <- w.Service.CleanUp(ctx) }()
		synctest.Wait()
		test(w, func() {
			<-time.After(iamtest.CleanupInterval)
			synctest.Wait()
		})
		stop()
		if err := <-done; err != nil {
			t.Errorf("stopped with %v", err)
		}
	})
}

func (w *world) isStored(token string) bool {
	w.t.Helper()
	_, err := w.Store.SessionByToken(w.t.Context(), sha256.Sum256([]byte(token)))
	if err != nil && !errors.Is(err, fault.ErrTokenInvalid) {
		w.t.Fatal(err)
	}

	return err == nil
}

func TestOneRunDeletesEveryExpiredSession(t *testing.T) {
	t.Parallel()
	cleaning(t, func(w *world, nextRun func()) {
		alice := w.person("alice")
		tokens := make([]string, 3)
		for i := range tokens {
			alice.logIn(uuid.NewV7())
			tokens[i] = alice.token
		}
		w.Clock.Advance(24 * time.Hour)
		alice.logIn(uuid.NewV7())
		nextRun()

		for i, token := range tokens {
			if w.isStored(token) {
				t.Errorf("session %d is still stored", i)
			}
		}
		if !w.isStored(alice.token) {
			t.Error("the live session is gone")
		}
	})
}

func TestCleaningUpKeepsTheLoginLimit(t *testing.T) {
	t.Parallel()
	cleaning(t, func(w *world, nextRun func()) {
		for range 5 {
			w.logInCode("alice", "not the right password")
		}
		nextRun()

		if got := w.logInCode("alice", iamtest.Password); got != "AUTH_LOGIN_LIMITED" {
			t.Errorf("sixth try = %s, want limited", got)
		}
	})
}

func TestALoginWindowIsForgottenAfterOneSpareWindow(t *testing.T) {
	t.Parallel()
	cleaning(t, func(w *world, nextRun func()) {
		window := w.Clock.Now().Truncate(time.Hour)
		w.logInCode("nobody", "not the right password")
		count := func() int {
			tries, err := w.Store.CountLogin(t.Context(), "nobody", window)
			if err != nil {
				t.Fatal(err)
			}

			return tries
		}
		w.Clock.Advance(time.Hour)
		nextRun()
		if got := count(); got != 2 {
			t.Errorf("tries = %d, want the last window kept", got)
		}
		w.Clock.Advance(time.Hour)
		nextRun()
		if got := count(); got != 1 {
			t.Errorf("tries = %d, want the window forgotten", got)
		}
	})
}

func TestAFailedRunIsRepeatedLater(t *testing.T) {
	t.Parallel()
	cleaning(t, func(w *world, nextRun func()) {
		alice := w.person("alice")
		w.Clock.Advance(24 * time.Hour)
		w.Store.Fail("DeleteExpired", fault.ErrStoreTimeout)
		nextRun()
		if !w.isStored(alice.token) {
			t.Fatal("the store did not fail")
		}
		nextRun()

		if w.isStored(alice.token) {
			t.Error("the next run did not try again")
		}
	})
}
