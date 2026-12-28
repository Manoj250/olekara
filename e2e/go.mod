module github.com/Manoj250/olekara/e2e

go 1.27.5

replace (
	github.com/Manoj250/olekara/libs/go => ../libs/go
	github.com/gocql/gocql => github.com/scylladb/gocql v1.21.0
)

require (
	github.com/Manoj250/olekara/libs/go v0.0.0-00010101000000-000000000000
	github.com/coder/websocket v1.8.17
	github.com/twmb/franz-go/pkg/kfake v0.0.0-20261223045904-d440928ec96b
)

require (
	github.com/alicebob/miniredis/v2 v2.41.0 // indirect
	github.com/beorn7/perks v1.0.1 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/datastax/go-cassandra-native-protocol v0.0.0-20260130100129-9d5b43677a33 // indirect
	github.com/gocql/gocql v1.7.0 // indirect
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/munnerz/goautoneg v0.0.0-20191010083416-a7dc8b61c822 // indirect
	github.com/pierrec/lz4/v4 v4.1.35 // indirect
	github.com/prometheus/client_golang v1.25.0 // indirect
	github.com/prometheus/client_model v0.6.3 // indirect
	github.com/prometheus/common v0.72.0 // indirect
	github.com/prometheus/procfs v0.22.0 // indirect
	github.com/twmb/franz-go v1.22.5 // indirect
	github.com/twmb/franz-go/pkg/kmsg v1.15.3 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/inf.v0 v0.9.1 // indirect
)
