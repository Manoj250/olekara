package redis_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/redis/rueidis"

	"github.com/Manoj250/olekara/libs/go/fanout/redis"
	"github.com/Manoj250/olekara/libs/go/fanout/redis/redisfake"
	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service/servicetest"
)

const anyPort = "127.0.0.1:0"

func startCluster(t *testing.T) (*redisfake.Cluster, *redis.Publisher) {
	t.Helper()
	cluster, err := redisfake.Start(anyPort, anyPort, anyPort)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cluster.Close)

	return cluster, connect(t, cluster.Addresses()[0])
}

func connect(t *testing.T, node string) *redis.Publisher {
	t.Helper()
	publisher, err := redis.NewPublisher(redis.LoadConfig(servicetest.Env(map[string]string{
		"REDIS_NODES": node,
	})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(publisher.Close)

	return publisher
}

func TestPublishReachesTheShardThatOwnsEachChannel(t *testing.T) {
	t.Parallel()
	cluster, publisher := startCluster(t)
	reachesEveryShard(t, publisher, cluster.Addresses()[0])
}

func TestRealRedisDeliversFromEveryShard(t *testing.T) {
	t.Parallel()
	node, _, _ := strings.Cut(servicetest.Real(t, "TEST_REDIS_NODES"), ",")
	reachesEveryShard(t, connect(t, node), node)
}

func reachesEveryShard(t *testing.T, publisher *redis.Publisher, node string) {
	t.Helper()
	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress: []string{node}, DisableCache: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, channel := range []string{"chat:a", "chat:b", "chat:c", "chat:d", "chat:e"} {
		dedicated, release := client.Dedicate()
		got := make(chan string, 1)
		dedicated.SetPubSubHooks(rueidis.PubSubHooks{
			OnMessage: func(message rueidis.PubSubMessage) { got <- message.Message },
		})
		subscribe := client.B().Ssubscribe().Channel(channel).Build()
		if err := dedicated.Do(t.Context(), subscribe).Error(); err != nil {
			t.Fatal(err)
		}
		receivers, err := publisher.Publish(t.Context(), channel, []byte("\x00hi"))
		if err != nil || receivers != 1 || <-got != "\x00hi" {
			t.Errorf("%s: receivers = %d, err = %v", channel, receivers, err)
		}
		release()
	}
}

func TestPublishToNobodyIsNotAnError(t *testing.T) {
	t.Parallel()
	_, publisher := startCluster(t)

	if receivers, err := publisher.Publish(t.Context(), "chat:a", nil); err != nil || receivers != 0 {
		t.Errorf("receivers = %d, err = %v", receivers, err)
	}
}

func TestPublishSurvivesARestartAndReportsAnOutage(t *testing.T) {
	t.Parallel()
	cluster, publisher := startCluster(t)
	cluster.Close()
	started := time.Now() //nolint:forbidigo // measures a real timeout
	_, err := publisher.Publish(t.Context(), "chat:a", nil)
	if !errors.Is(err, fault.ErrFanoutUnavailable) {
		t.Errorf("err = %v, want unavailable", err)
	}
	if waited := time.Since(started); waited > 3*time.Second { //nolint:forbidigo // same
		t.Errorf("waited %s for a dead cluster", waited)
	}
	if err = cluster.Restart(); err != nil {
		t.Fatal(err)
	}
	for range 50 {
		if _, err = publisher.Publish(t.Context(), "chat:a", nil); err == nil {
			return
		}
	}
	t.Errorf("err = %v after the restart", err)
}
