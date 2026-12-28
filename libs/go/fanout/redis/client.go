package redis

import (
	"context"
	"time"

	"github.com/redis/rueidis"

	"github.com/Manoj250/olekara/libs/go/fault"
	"github.com/Manoj250/olekara/libs/go/service"
)

type Config struct {
	Nodes   []string
	Timeout time.Duration
}

func LoadConfig(env *service.Env) Config {
	return Config{
		Nodes: env.List("REDIS_NODES", ""),
		// A live event that is a second late is worth less than the writes waiting behind it.
		Timeout: env.Duration("REDIS_PUBLISH_TIMEOUT", time.Second),
	}
}

type Publisher struct {
	client  rueidis.Client
	timeout time.Duration
}

func NewPublisher(config Config) (*Publisher, error) {
	client, err := rueidis.NewClient(rueidis.ClientOption{
		InitAddress: config.Nodes, DisableCache: true, ConnWriteTimeout: config.Timeout,
	})
	if err != nil {
		return nil, fault.ErrFanoutUnavailable.Wrap(err)
	}

	return &Publisher{client, config.Timeout}, nil
}

func (p *Publisher) Close() { p.client.Close() }

func (p *Publisher) Publish(ctx context.Context, channel string, payload []byte) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	publish := p.client.B().Spublish().Channel(channel).Message(rueidis.BinaryString(payload)).Build()
	receivers, err := p.client.Do(ctx, publish).AsInt64()
	if err != nil {
		return 0, fault.ErrFanoutUnavailable.Wrap(err)
	}

	return receivers, nil
}
