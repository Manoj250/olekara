package scyllafake

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/datastax/go-cassandra-native-protocol/datatype"
)

var (
	createTable = regexp.MustCompile(`(?s)CREATE TABLE (\w+) \((.*?)\n\)`)
	primaryKey  = regexp.MustCompile(`PRIMARY KEY \(\(([^)]+)\)(?:, (\w+))?\)`)
	columnLine  = regexp.MustCompile(`(?m)^  (\w+) (uuid|bigint|blob|timestamp),`)
)

type column struct {
	name string
	kind datatype.DataType
}

// cell keeps its write time: the highest one wins, and a tie goes to the larger value.
type cell struct {
	value   []byte
	written int64
}

type row map[string]cell

type table struct {
	name       string
	columns    map[string]column
	partition  []string
	clustering string
	rows       map[string]map[string]row
}

type Tables struct {
	mu     sync.Mutex
	tables map[string]*table
	clock  int64
}

func NewTables(schema string) *Tables {
	t := &Tables{tables: map[string]*table{}}
	for _, create := range createTable.FindAllStringSubmatch(schema, -1) {
		key := primaryKey.FindStringSubmatch(create[2])
		created := &table{
			name: create[1], columns: map[string]column{}, partition: strings.Split(key[1], ", "),
			clustering: key[2], rows: map[string]map[string]row{},
		}
		for _, line := range columnLine.FindAllStringSubmatch(create[2], -1) {
			created.columns[line[1]] = column{line[1], typeOf(line[2])}
		}
		t.tables[created.name] = created
	}

	return t
}

// now is the coordinator's clock in microseconds, which never repeats.
func (t *Tables) now() int64 {
	t.clock = max(t.clock+1, time.Now().UnixMicro()) //nolint:forbidigo // a server's own clock

	return t.clock
}

func (t *table) partitionKey(values map[string][]byte) string {
	parts := make([][]byte, len(t.partition))
	for i, name := range t.partition {
		parts[i] = values[name]
	}

	return string(bytes.Join(parts, nil))
}

func (t *table) write(values map[string][]byte, written int64) {
	partition, clustering := t.partitionKey(values), string(values[t.clustering])
	if t.rows[partition] == nil {
		t.rows[partition] = map[string]row{}
	}
	stored := t.rows[partition][clustering]
	if stored == nil {
		stored = row{}
		t.rows[partition][clustering] = stored
	}
	for name, value := range values {
		old, exists := stored[name]
		newer := cmp.Or(cmp.Compare(written, old.written), bytes.Compare(value, old.value))
		if !exists || newer > 0 {
			stored[name] = cell{bytes.Clone(value), written}
		}
	}
}

func (t *table) read(partition string, descending bool) []row {
	rows := slices.SortedFunc(maps.Values(t.rows[partition]), func(a, b row) int {
		return t.compare(a[t.clustering].value, b[t.clustering].value)
	})
	if descending {
		slices.Reverse(rows)
	}

	return rows
}

func (t *table) compare(a, b []byte) int {
	if t.columns[t.clustering].kind == datatype.Bigint {
		return cmp.Compare(number(a), number(b))
	}

	return bytes.Compare(a, b)
}

func number(value []byte) int64 {
	return int64(binary.BigEndian.Uint64(value)) //nolint:gosec // CQL bigint is two's complement
}
