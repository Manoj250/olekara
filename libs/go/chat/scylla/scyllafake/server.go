// Package scyllafake follows https://docs.scylladb.com/manual/branch-2026.1/cql/dml/
package scyllafake

import (
	"context"
	"fmt"
	"net"
	"sync"

	"github.com/datastax/go-cassandra-native-protocol/datatype"
	"github.com/datastax/go-cassandra-native-protocol/message"
	"github.com/datastax/go-cassandra-native-protocol/primitive"
)

type Server struct {
	*Tables

	listener net.Listener
	serving  sync.WaitGroup
	mu       sync.Mutex
	open     map[net.Conn]bool
	closed   bool
}

// Start creates the tables from a schema file's text, and stops when the context ends.
func Start(ctx context.Context, address, schema string) (*Server, error) {
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", address, err)
	}
	s := &Server{Tables: NewTables(schema), listener: listener, open: map[net.Conn]bool{}}
	s.serving.Go(s.accept)
	context.AfterFunc(ctx, s.Close)

	return s, nil
}

// Close drops every connection, as a crashed node does.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	_ = s.listener.Close() //nolint:errcheck // closing twice is fine
	for conn := range s.open {
		_ = conn.Close() //nolint:errcheck // the peer may have left already
	}
	s.mu.Unlock()
	s.serving.Wait()
}

func (s *Server) accept() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		if !s.track(conn) {
			return
		}
		s.serving.Go(func() {
			s.serve(conn)
			s.forget(conn)
		})
	}
}

func (s *Server) track(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		_ = conn.Close() //nolint:errcheck // nobody was served

		return false
	}
	s.open[conn] = true

	return true
}

func (s *Server) forget(conn net.Conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, conn)
	_ = conn.Close() //nolint:errcheck // the peer may have left already
}

func (s *Server) prepare(query string) message.Message {
	statement, err := s.parse(query)
	if err != nil {
		return &message.Invalid{ErrorMessage: err.Error()}
	}
	partition := make([]uint16, len(statement.table.partition))
	for i, name := range statement.table.partition {
		for position, bound := range statement.bound {
			if bound.name == name {
				partition[i] = uint16(position)
			}
		}
	}

	return &message.PreparedResult{
		PreparedQueryId: []byte(query),
		VariablesMetadata: &message.VariablesMetadata{
			PkIndices: partition, Columns: metadata(statement.table, statement.bound),
		},
		ResultMetadata: rowsMetadata(statement),
	}
}

func (s *Server) execute(query string, values []*primitive.Value) message.Message {
	statement, err := s.parse(query)
	if err != nil {
		return &message.Unprepared{ErrorMessage: err.Error(), Id: []byte(query)}
	}
	bound := make([][]byte, len(values))
	for i, value := range values {
		bound[i] = value.Contents
	}
	rows := statement.run(s.Tables, bound)
	if statement.columns == nil {
		return &message.VoidResult{}
	}

	return &message.RowsResult{Metadata: rowsMetadata(statement), Data: rows}
}

func rowsMetadata(statement *statement) *message.RowsMetadata {
	return &message.RowsMetadata{
		ColumnCount: int32(len(statement.columns)), //nolint:gosec // a handful of columns
		Columns:     metadata(statement.table, statement.columns),
	}
}

func metadata(table *table, columns []column) []*message.ColumnMetadata {
	described := make([]*message.ColumnMetadata, len(columns))
	for i, column := range columns {
		described[i] = &message.ColumnMetadata{
			Keyspace: "chat", Table: table.name, Name: column.name, Type: column.kind,
		}
	}

	return described
}

func typeOf(name string) datatype.DataType {
	return map[string]datatype.DataType{
		"uuid": datatype.Uuid, "bigint": datatype.Bigint,
		"blob": datatype.Blob, "timestamp": datatype.Timestamp,
	}[name]
}
