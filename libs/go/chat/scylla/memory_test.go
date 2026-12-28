package scylla_test

import (
	"errors"
	"testing"

	"github.com/Manoj250/olekara/libs/go/chat/chattest"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/fault"
)

func TestMemoryKeepsTheMessageStoreContract(t *testing.T) {
	t.Parallel()
	chattest.RunMessageStore(t, scylla.NewMemory())
}

func TestMemoryKeepsTheWatermarkStoreContract(t *testing.T) {
	t.Parallel()
	chattest.RunWatermarkStore(t, scylla.NewMemory())
}

func TestMemoryFailsOnDemand(t *testing.T) {
	t.Parallel()
	store := scylla.NewMemory()
	store.Fail("PutIDs", fault.ErrStoreTimeout)

	if err := store.PutIDs(t.Context(), nil); !errors.Is(err, fault.ErrStoreTimeout) {
		t.Errorf("err = %v, want a store timeout", err)
	}
	if err := store.PutIDs(t.Context(), nil); err != nil {
		t.Errorf("second call err = %v, want none", err)
	}
}
