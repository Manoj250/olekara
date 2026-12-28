package kafka

import "encoding/binary"

const (
	murmurSeed  = 0x9747b28c
	murmurMix   = 0x5bd1e995
	murmurShift = 24
	wordSize    = 4
	positive    = 0x7fffffff
)

func partitionFor(key string, partitions int) int {
	return int(Murmur2([]byte(key))&positive) % partitions
}

// Murmur2 must match Kafka's own hash, or a chat gets two writers.
func Murmur2(key []byte) uint32 {
	hash := murmurSeed ^ uint32(len(key)) //nolint:gosec // keys are far below 4 GiB
	for ; len(key) >= wordSize; key = key[wordSize:] {
		word := binary.LittleEndian.Uint32(key) * murmurMix
		hash = hash*murmurMix ^ (word^word>>murmurShift)*murmurMix
	}
	if len(key) > 0 {
		var tail [wordSize]byte
		copy(tail[:], key)
		hash = (hash ^ binary.LittleEndian.Uint32(tail[:])) * murmurMix
	}
	hash = (hash ^ hash>>13) * murmurMix

	return hash ^ hash>>15
}
