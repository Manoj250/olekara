// Package redisfake follows https://redis.io/docs/latest/develop/pubsub/#sharded-pubsub
package redisfake

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/alicebob/miniredis/v2/server"
)

const (
	slotCount   = 16384
	peersPerKey = 2 // CLUSTER SLOTS lists host and port, then an id.
	version     = "7.4.0"
)

type Cluster struct {
	mu     sync.Mutex
	shards []*shard
}

type shard struct {
	cluster     *Cluster
	address     string
	first, last int
	server      *server.Server
	subscribers map[string]map[*server.Peer]bool
}

// Start gives every address an equal share of the slots.
func Start(addresses ...string) (*Cluster, error) {
	c := &Cluster{}
	for i, address := range addresses {
		s := &shard{
			cluster: c, address: address,
			first: i * slotCount / len(addresses), last: (i+1)*slotCount/len(addresses) - 1,
		}
		c.shards = append(c.shards, s)
		if err := s.listen(); err != nil {
			c.Close()

			return nil, err
		}
	}

	return c, nil
}

func (c *Cluster) Addresses() []string {
	addresses := make([]string, len(c.shards))
	for i, s := range c.shards {
		addresses[i] = s.address
	}

	return addresses
}

// Restart drops every connection and subscription, as a crashed cluster does.
func (c *Cluster) Restart() error {
	c.Close()
	failures := make([]error, len(c.shards))
	for i, s := range c.shards {
		failures[i] = s.listen()
	}

	return errors.Join(failures...)
}

func (c *Cluster) Close() {
	for _, s := range c.shards {
		if s.server != nil {
			s.server.Close()
		}
	}
}

func (s *shard) listen() error {
	started, err := server.NewServer(s.address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.address, err)
	}
	s.server, s.address = started, started.Addr().String()
	s.subscribers = map[string]map[*server.Peer]bool{}
	for name, command := range map[string]server.Cmd{
		"HELLO": s.hello, "CLIENT": s.client, "PING": s.ping, "CLUSTER": s.slots,
		"SPUBLISH": s.publish, "SSUBSCRIBE": s.subscribe, "SUNSUBSCRIBE": s.unsubscribe,
	} {
		if err := started.Register(name, command); err != nil {
			return fmt.Errorf("register %s: %w", name, err)
		}
	}

	return nil
}

func (s *shard) hello(peer *server.Peer, _ string, args []string) {
	peer.Resp3 = len(args) > 0 && args[0] == "3"
	fields := []string{"server", "redis", "version", version, "mode", "cluster", "role", "master"}
	peer.Block(func(w *server.Writer) {
		w.WriteMapLen(len(fields) / 2) //nolint:mnd // key and value
		for _, field := range fields {
			w.WriteBulk(field)
		}
	})
}

func (s *shard) client(peer *server.Peer, _ string, _ []string) { peer.WriteOK() }

func (s *shard) ping(peer *server.Peer, _ string, _ []string) { peer.WriteInline("PONG") }

func (s *shard) slots(peer *server.Peer, _ string, args []string) {
	if len(args) != 1 || !strings.EqualFold(args[0], "SLOTS") {
		peer.WriteError("ERR unknown subcommand")

		return
	}
	peer.Block(func(w *server.Writer) {
		w.WriteLen(len(s.cluster.shards))
		for _, owner := range s.cluster.shards {
			host, port, _ := net.SplitHostPort(owner.address) //nolint:errcheck // it listens there
			number, _ := strconv.Atoi(port)                   //nolint:errcheck // it listens there
			w.WriteLen(3)                                     //nolint:mnd // first, last, node
			w.WriteInt(owner.first)
			w.WriteInt(owner.last)
			w.WriteLen(peersPerKey + 1)
			w.WriteBulk(host)
			w.WriteInt(number)
			w.WriteBulk(owner.address)
		}
	})
}

// owns answers MOVED or CROSSSLOT itself, as Redis does.
func (s *shard) owns(peer *server.Peer, channels ...string) bool {
	slot := hashSlot(channels[0])
	for _, channel := range channels[1:] {
		if hashSlot(channel) != slot {
			peer.WriteError("CROSSSLOT Keys in request don't hash to the same slot")

			return false
		}
	}
	for _, owner := range s.cluster.shards {
		if owner != s && owner.first <= slot && slot <= owner.last {
			peer.WriteError(fmt.Sprintf("MOVED %d %s", slot, owner.address))

			return false
		}
	}

	return true
}

func (s *shard) publish(peer *server.Peer, _ string, args []string) {
	if !s.owns(peer, args[0]) {
		return
	}
	s.cluster.mu.Lock()
	defer s.cluster.mu.Unlock()
	for subscriber := range s.subscribers[args[0]] {
		subscriber.Block(func(w *server.Writer) {
			w.WritePushLen(len(args) + 1)
			w.WriteBulk("smessage")
			w.WriteBulk(args[0])
			w.WriteBulk(args[1])
		})
		subscriber.Flush()
	}
	peer.WriteInt(len(s.subscribers[args[0]]))
}

func (s *shard) subscribe(peer *server.Peer, _ string, channels []string) {
	if !s.owns(peer, channels...) {
		return
	}
	s.cluster.mu.Lock()
	defer s.cluster.mu.Unlock()
	for _, channel := range channels {
		if s.subscribers[channel] == nil {
			s.subscribers[channel] = map[*server.Peer]bool{}
		}
		s.subscribers[channel][peer] = true
		confirm(peer, "ssubscribe", channel)
		peer.OnDisconnect(func() { s.drop(peer, channel) })
	}
}

func (s *shard) unsubscribe(peer *server.Peer, _ string, channels []string) {
	for _, channel := range channels {
		s.drop(peer, channel)
		confirm(peer, "sunsubscribe", channel)
	}
}

func (s *shard) drop(peer *server.Peer, channel string) {
	s.cluster.mu.Lock()
	defer s.cluster.mu.Unlock()
	delete(s.subscribers[channel], peer)
}

func confirm(peer *server.Peer, kind, channel string) {
	peer.Block(func(w *server.Writer) {
		w.WritePushLen(3) //nolint:mnd // kind, channel, count
		w.WriteBulk(kind)
		w.WriteBulk(channel)
		w.WriteInt(1)
	})
}

// hashSlot is CRC16/XMODEM, as in the cluster specification.
func hashSlot(channel string) int {
	const polynomial, topBit, byteBits = 0x1021, 0x8000, 8
	crc := uint16(0)
	for _, char := range []byte(channel) {
		crc ^= uint16(char) << byteBits
		for range byteBits {
			carry := crc & topBit
			crc <<= 1
			if carry != 0 {
				crc ^= polynomial
			}
		}
	}

	return int(crc) % slotCount
}
