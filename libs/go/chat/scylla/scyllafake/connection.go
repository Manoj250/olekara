package scyllafake

import (
	"bufio"
	"encoding/binary"
	"net"
	"strings"
	"uuid"

	"github.com/datastax/go-cassandra-native-protocol/datatype"
	"github.com/datastax/go-cassandra-native-protocol/frame"
	"github.com/datastax/go-cassandra-native-protocol/message"
)

const Datacenter = "local"

// serve answers one connection's requests in the order they arrive.
func (s *Server) serve(conn net.Conn) {
	codec, in, out := frame.NewCodec(), bufio.NewReader(conn), bufio.NewWriter(conn)
	for {
		request, err := codec.DecodeFrame(in)
		if err != nil {
			return
		}
		answer := frame.NewFrame(request.Header.Version, request.Header.StreamId,
			s.answer(request.Body.Message, conn.LocalAddr()))
		if codec.EncodeFrame(answer, out) != nil || out.Flush() != nil {
			return
		}
	}
}

func (s *Server) answer(request message.Message, address net.Addr) message.Message {
	switch request := request.(type) {
	case *message.Options:
		return &message.Supported{}
	case *message.Startup, *message.Register:
		return &message.Ready{}
	case *message.Prepare:
		return s.prepare(request.Query)
	case *message.Execute:
		return s.execute(string(request.QueryId), request.Options.PositionalValues)
	case *message.Query:
		return system(request.Query, address)
	default:
		return &message.ProtocolError{ErrorMessage: "the fake does not know this request"}
	}
}

// system describes a cluster of one node; the driver can live without anything else.
func system(query string, address net.Addr) message.Message {
	if keyspace, ok := strings.CutPrefix(query, "USE "); ok {
		return &message.SetKeyspaceResult{Keyspace: strings.Trim(keyspace, `"`)}
	}
	if strings.Contains(query, "FROM system.local") {
		return localNode(address)
	}

	return rows([]fact{{"nothing", datatype.Int, nil}})
}

type fact struct {
	name  string
	kind  datatype.DataType
	value []byte
}

func localNode(address net.Addr) message.Message {
	host, _, _ := net.SplitHostPort(address.String()) //nolint:errcheck // our own listener
	ip, id := net.ParseIP(host).To4(), uuid.MustParse("c0d1d21e-bb01-4196-86db-bc317bc1796a")
	node := []fact{
		{"key", datatype.Varchar, []byte("local")},
		{"data_center", datatype.Varchar, []byte(Datacenter)},
		{"rack", datatype.Varchar, []byte("rack1")},
		{"host_id", datatype.Uuid, id[:]},
		{"schema_version", datatype.Uuid, id[:]},
		{"rpc_address", datatype.Inet, ip},
		{"broadcast_address", datatype.Inet, ip},
		{"partitioner", datatype.Varchar, []byte("org.apache.cassandra.dht.Murmur3Partitioner")},
		{"release_version", datatype.Varchar, []byte("3.0.8")}, // What ScyllaDB reports.
		{"tokens", datatype.NewSet(datatype.Varchar), oneToken("0")},
	}

	return rows(node, node)
}

// oneToken is a set of one: its count, then the token's length and text.
func oneToken(token string) []byte {
	set := binary.BigEndian.AppendUint32(nil, 1)
	set = binary.BigEndian.AppendUint32(set, uint32(len(token))) //nolint:gosec // one digit

	return append(set, token...)
}

func rows(columns []fact, data ...[]fact) message.Message {
	result := &message.RowsResult{
		Metadata: &message.RowsMetadata{ColumnCount: int32(len(columns))}, //nolint:gosec // few
		Data:     message.RowSet{},
	}
	for _, column := range columns {
		result.Metadata.Columns = append(result.Metadata.Columns, &message.ColumnMetadata{
			Keyspace: "system", Table: "local", Name: column.name, Type: column.kind,
		})
	}
	for _, facts := range data {
		row := make(message.Row, len(facts))
		for i, known := range facts {
			row[i] = known.value
		}
		result.Data = append(result.Data, row)
	}

	return result
}
