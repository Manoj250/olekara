// Package redis follows https://redis.io/docs/latest/develop/pubsub/#sharded-pubsub
package redis

import (
	"context"

	"github.com/Manoj250/olekara/libs/go/faults"
)

// Redis drops a subscriber whose buffer fills up; here its messages are dropped instead.
const subscriberBuffer = 1024

type Memory struct {
	faults.Guard

	subscribers map[string][]chan []byte
}

func NewMemory() *Memory { return &Memory{subscribers: map[string][]chan []byte{}} }

func (m *Memory) Publish(ctx context.Context, channel string, payload []byte) (int64, error) {
	var receivers int64
	err := m.Run(ctx, "Publish", func() error {
		for _, subscriber := range m.subscribers[channel] {
			select {
			case subscriber <- payload:
				receivers++
			default:
			}
		}

		return nil
	})

	return receivers, err
}

func (m *Memory) Subscribe(channel string) <-chan []byte {
	messages := make(chan []byte, subscriberBuffer)
	m.Always(func() { m.subscribers[channel] = append(m.subscribers[channel], messages) })

	return messages
}
