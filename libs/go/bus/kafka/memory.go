// Package kafka follows https://kafka.apache.org/documentation/#design_consumerposition
package kafka

import (
	"context"
	"errors"
	"slices"

	"github.com/Manoj250/olekara/libs/go/bus"
	"github.com/Manoj250/olekara/libs/go/faults"
)

var ErrNotOwner = errors.New("the partition belongs to another member")

type groupKey struct{ topic, group string }

type group struct {
	members   []*Member
	committed []int64
	position  []int64
}

type Memory struct {
	faults.Guard

	partitions int
	logs       map[string][][]bus.Record
	groups     map[groupKey]*group
	produced   chan struct{}
}

type Member struct {
	broker *Memory
	topic  string
	group  *group
}

func NewMemory(partitions int) *Memory {
	return &Memory{
		partitions: partitions,
		logs:       map[string][][]bus.Record{},
		groups:     map[groupKey]*group{},
		produced:   make(chan struct{}),
	}
}

func (m *Memory) Produce(ctx context.Context, topic, key string, value []byte) error {
	return m.Run(ctx, "Produce", func() error {
		partition := partitionFor(key, m.partitions)
		logs := m.topic(topic)
		logs[partition] = append(logs[partition], bus.Record{
			Topic: topic, Partition: partition, Offset: int64(len(logs[partition])),
			Key: key, Value: value,
		})
		close(m.produced)
		m.produced = make(chan struct{})

		return nil
	})
}

func (m *Memory) Join(topic, name string) *Member {
	member := &Member{broker: m, topic: topic}
	m.Always(func() {
		key := groupKey{topic, name}
		if m.groups[key] == nil {
			m.groups[key] = &group{
				committed: make([]int64, m.partitions),
				position:  make([]int64, m.partitions),
			}
		}
		member.group = m.groups[key]
		member.group.rebalance(append(member.group.members, member))
	})

	return member
}

func (c *Member) Leave() {
	c.broker.Always(func() {
		c.group.rebalance(slices.DeleteFunc(c.group.members, func(other *Member) bool {
			return other == c
		}))
	})
}

func (c *Member) Poll(ctx context.Context, limit int) ([]bus.Record, error) {
	for {
		var records []bus.Record
		var produced chan struct{}
		err := c.broker.Run(ctx, "Poll", func() error {
			records, produced = c.fetch(limit), c.broker.produced

			return nil
		})
		if err != nil || len(records) > 0 {
			return records, err
		}
		select {
		case <-ctx.Done():
		case <-produced:
		}
	}
}

func (c *Member) Commit(ctx context.Context, records []bus.Record) error {
	return c.broker.Run(ctx, "Commit", func() error {
		for _, record := range records {
			if !c.owns(record.Partition) {
				return ErrNotOwner
			}
			next := record.Offset + 1
			c.group.committed[record.Partition] = max(c.group.committed[record.Partition], next)
		}

		return nil
	})
}

func (c *Member) fetch(limit int) []bus.Record {
	var records []bus.Record
	for partition, log := range c.broker.topic(c.topic) {
		if !c.owns(partition) {
			continue
		}
		pending := log[c.group.position[partition]:]
		pending = pending[:min(limit-len(records), len(pending))]
		c.group.position[partition] += int64(len(pending))
		records = append(records, pending...)
	}

	return records
}

func (c *Member) owns(partition int) bool {
	members := c.group.members

	return len(members) > 0 && members[partition%len(members)] == c
}

func (g *group) rebalance(members []*Member) {
	g.members = members
	copy(g.position, g.committed)
}

func (m *Memory) topic(name string) [][]bus.Record {
	if m.logs[name] == nil {
		m.logs[name] = make([][]bus.Record, m.partitions)
	}

	return m.logs[name]
}
