package bus

import "context"

const (
	TopicMessages  = "messages"
	TopicBroadcast = "broadcast"
	TopicReceipts  = "receipts"
)

type Record struct {
	Topic     string
	Partition int
	Offset    int64
	Key       string
	Value     []byte
}

type Producer interface {
	// Produce returns only once the record is durable.
	Produce(ctx context.Context, topic, key string, value []byte) error
}

type Consumer interface {
	// Poll waits for at least one record and returns at most limit.
	Poll(ctx context.Context, limit int) ([]Record, error)
	Commit(ctx context.Context, records []Record) error
}
