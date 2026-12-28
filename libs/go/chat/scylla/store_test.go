package scylla_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/Manoj250/olekara/libs/go/chat"
	"github.com/Manoj250/olekara/libs/go/chat/chattest"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/chat/scylla/scyllafake"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

// Each test needs an address of its own, because the driver knows a node by its IP.
func connect(t *testing.T, address string) (*scylla.Store, *scyllafake.Server) {
	t.Helper()
	server, err := scyllafake.Start(t.Context(), address, scylla.Schema)
	if err != nil {
		t.Fatal(err)
	}

	return open(t, address, scyllafake.Datacenter), server
}

func open(t *testing.T, address, datacenter string) *scylla.Store {
	t.Helper()
	store, err := scylla.Connect(scylla.LoadConfig(servicetest.Env(map[string]string{
		"SCYLLA_HOSTS": address, "SCYLLA_DATACENTER": datacenter,
	})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)

	return store
}

func TestOurCQLKeepsTheStoreContracts(t *testing.T) {
	t.Parallel()
	store, _ := connect(t, "127.0.0.1:19042")
	chattest.RunMessageStore(t, store)
	chattest.RunWatermarkStore(t, store)
}

func TestRealScyllaKeepsTheStoreContracts(t *testing.T) {
	t.Parallel()
	store := open(t, servicetest.Real(t, "TEST_SCYLLA_HOSTS"), "datacenter1")
	chattest.RunMessageStore(t, store)
	chattest.RunWatermarkStore(t, store)
}

func TestAnOutageIsWorthRetrying(t *testing.T) {
	t.Parallel()
	store, server := connect(t, "127.0.0.1:19043")
	server.Close()
	mark := chat.Watermark{ChatID: uuid.NewV7(), UserID: uuid.NewV7(), Read: 1}

	if err := store.RaiseWatermark(t.Context(), mark); !errors.Is(err, fault.ErrStoreTimeout) {
		t.Errorf("err = %v, want a store timeout", err)
	}
}
