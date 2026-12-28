package e2e_test

import (
	"maps"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/chat/scylla"
	"github.com/Manoj250/olekara/libs/go/chat/scylla/scyllafake"
	"github.com/Manoj250/olekara/libs/go/fanout/redis/redisfake"
)

const (
	scyllaAddress = "127.0.0.1:19142"
	partitions    = 64
)

func (d *deployment) useFakeStores(t *testing.T) {
	t.Helper()
	kafka, err := kfake.NewCluster(kfake.NumBrokers(1),
		kfake.SeedTopics(partitions, bus.TopicMessages, bus.TopicBroadcast, bus.TopicReceipts))
	must(t, err)
	t.Cleanup(kafka.Close)
	redis, err := redisfake.Start("127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:0")
	must(t, err)
	t.Cleanup(redis.Close)
	_, err = scyllafake.Start(t.Context(), scyllaAddress, scylla.Schema)
	must(t, err)
	d.restartRedis = redis.Restart
	maps.Copy(d.env, map[string]string{
		"KAFKA_BROKERS": strings.Join(kafka.ListenAddrs(), ","),
		"REDIS_NODES":   strings.Join(redis.Addresses(), ","),
		"SCYLLA_HOSTS":  scyllaAddress, "SCYLLA_DATACENTER": scyllafake.Datacenter,
		"IDENTITY_STORE": "memory",
	})
}

// useRealStores expects the ones that cluster/test.sh starts.
func (d *deployment) useRealStores(t *testing.T) {
	t.Helper()
	d.restartRedis = func() error {
		return exec.CommandContext(t.Context(), "docker", "compose",
			"--file", "../cluster/compose.yaml", "restart", "redis-1", "redis-2", "redis-3").Run()
	}
	maps.Copy(d.env, map[string]string{
		"KAFKA_BROKERS": os.Getenv("TEST_KAFKA_BROKERS"),
		"REDIS_NODES":   os.Getenv("TEST_REDIS_NODES"),
		"SCYLLA_HOSTS":  os.Getenv("TEST_SCYLLA_HOSTS"), "SCYLLA_DATACENTER": "datacenter1",
		"DATABASE_URL": os.Getenv("TEST_DATABASE_URL"),
	})
}
