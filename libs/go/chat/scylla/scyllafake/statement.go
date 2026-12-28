package scyllafake

import (
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/datastax/go-cassandra-native-protocol/datatype"
	"github.com/datastax/go-cassandra-native-protocol/message"
)

var (
	insertInto = regexp.MustCompile(`^INSERT INTO (\w+) \(([^)]+)\) VALUES \([?, ]+\)$`)
	update     = regexp.MustCompile(`^UPDATE (\w+) USING TIMESTAMP \? SET (\w+) = \? WHERE (.+)$`)
	selectFrom = regexp.MustCompile(
		`^SELECT (.+) FROM (\w+) WHERE (.+?)(?: ORDER BY (\w+) (ASC|DESC))?( LIMIT \?)?$`)
	condition = regexp.MustCompile(`^(\w+) (=|<|>) \?$`)

	errStatement = errors.New("not a statement this fake knows")
)

type filter struct{ name, operator string }

type statement struct {
	table      *table
	bound      []column
	columns    []column
	filters    []filter
	descending bool
	run        func(tables *Tables, bound [][]byte) message.RowSet
}

func (t *Tables) parse(query string) (*statement, error) {
	if parts := insertInto.FindStringSubmatch(query); parts != nil {
		return t.insert(parts)
	}
	if parts := update.FindStringSubmatch(query); parts != nil {
		return t.update(parts)
	}
	if parts := selectFrom.FindStringSubmatch(query); parts != nil {
		return t.selectRows(parts)
	}

	return nil, fmt.Errorf("%w: %s", errStatement, query)
}

func (t *Tables) insert(parts []string) (*statement, error) {
	s := &statement{table: t.tables[parts[1]]}
	s.run = func(tables *Tables, bound [][]byte) message.RowSet {
		tables.mu.Lock()
		defer tables.mu.Unlock()
		s.table.write(named(s.bound, bound), tables.now())

		return nil
	}

	return s, s.bind(strings.Split(parts[2], ", ")...)
}

func (t *Tables) update(parts []string) (*statement, error) {
	s := &statement{table: t.tables[parts[1]], bound: []column{{"[timestamp]", datatype.Bigint}}}
	s.run = func(tables *Tables, bound [][]byte) message.RowSet {
		tables.mu.Lock()
		defer tables.mu.Unlock()
		s.table.write(named(s.bound[1:], bound[1:]), number(bound[0]))

		return nil
	}
	if err := s.bind(parts[2]); err != nil {
		return nil, err
	}

	return s, s.where(parts[3])
}

func (t *Tables) selectRows(parts []string) (*statement, error) {
	s := &statement{table: t.tables[parts[2]], descending: parts[5] == "DESC"}
	s.run = s.query
	if err := s.where(parts[3]); err != nil {
		return nil, err
	}
	if parts[4] != "" && parts[4] != s.table.clustering {
		return nil, fmt.Errorf("%w: order by %s", errStatement, parts[4])
	}
	for name := range strings.SplitSeq(parts[1], ", ") {
		known, ok := s.table.columns[name]
		if !ok {
			return nil, fmt.Errorf("%w: no column %s", errStatement, name)
		}
		s.columns = append(s.columns, known)
	}
	if parts[6] != "" {
		s.bound = append(s.bound, column{"[limit]", datatype.Int})
	}

	return s, nil
}

func (s *statement) bind(names ...string) error {
	for _, name := range names {
		if s.table == nil || s.table.columns[name].kind == nil {
			return fmt.Errorf("%w: no column %s", errStatement, name)
		}
		s.bound = append(s.bound, s.table.columns[name])
	}

	return nil
}

func (s *statement) where(text string) error {
	for part := range strings.SplitSeq(text, " AND ") {
		parts := condition.FindStringSubmatch(part)
		if parts == nil {
			return fmt.Errorf("%w: %s", errStatement, part)
		}
		if err := s.bind(parts[1]); err != nil {
			return err
		}
		s.filters = append(s.filters, filter{parts[1], parts[2]})
	}
	for i, name := range s.table.partition {
		if i >= len(s.filters) || s.filters[i] != (filter{name, "="}) {
			return fmt.Errorf("%w: needs the whole partition key", errStatement)
		}
	}

	return nil
}

func (s *statement) query(tables *Tables, bound [][]byte) message.RowSet {
	tables.mu.Lock()
	defer tables.mu.Unlock()
	limit := -1
	if len(bound) > len(s.filters) {
		limit = int(binary.BigEndian.Uint32(bound[len(s.filters)]))
	}
	found := message.RowSet{}
	partition := s.table.partitionKey(named(s.bound[:len(s.filters)], bound))
	for _, stored := range s.table.read(partition, s.descending) {
		if len(found) == limit {
			break
		}
		if !s.matches(stored, bound) {
			continue
		}
		answer := make(message.Row, len(s.columns))
		for i, column := range s.columns {
			answer[i] = stored[column.name].value
		}
		found = append(found, answer)
	}

	return found
}

func (s *statement) matches(stored row, bound [][]byte) bool {
	for i, filter := range s.filters[len(s.table.partition):] {
		order := s.table.compare(stored[filter.name].value, bound[len(s.table.partition)+i])
		if filter.operator == "=" && order != 0 ||
			filter.operator == "<" && order >= 0 || filter.operator == ">" && order <= 0 {
			return false
		}
	}

	return true
}

func named(columns []column, values [][]byte) map[string][]byte {
	byName := map[string][]byte{}
	for i, column := range columns {
		byName[column.name] = values[i]
	}

	return byName
}
