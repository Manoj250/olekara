package redis_test

import (
	"errors"
	"testing"

	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func TestPublishReachesOnlyThatChannel(t *testing.T) {
	t.Parallel()
	bus := redis.NewMemory()
	wanted, other := bus.Subscribe("chat:1"), bus.Subscribe("chat:2")

	receivers, err := bus.Publish(t.Context(), "chat:1", []byte("hi"))
	if err != nil || receivers != 1 {
		t.Fatalf("receivers = %d, err = %v, want 1 and none", receivers, err)
	}
	if string(<-wanted) != "hi" || len(other) != 0 {
		t.Error("the message went to the wrong channel")
	}
}

func TestPublishWithNoSubscribersIsNotAnError(t *testing.T) {
	t.Parallel()
	receivers, err := redis.NewMemory().Publish(t.Context(), "chat:1", nil)
	if receivers != 0 || err != nil {
		t.Errorf("receivers = %d, err = %v, want 0 and none", receivers, err)
	}
}

func TestPublishFailsOnDemand(t *testing.T) {
	t.Parallel()
	bus := redis.NewMemory()
	bus.Fail("Publish", fault.ErrFanoutUnavailable)

	if _, err := bus.Publish(t.Context(), "c", nil); !errors.Is(err, fault.ErrFanoutUnavailable) {
		t.Errorf("err = %v, want fanout unavailable", err)
	}
}
