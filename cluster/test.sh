#!/usr/bin/env bash
# Starts real stores and runs every test that can use them. Needs Linux, Docker, Go and Elixir.
set -Eeuo pipefail
cd "$(dirname "$0")/.."

SERVICE_API_KEY=$(openssl rand -hex 32)
METRICS_API_KEY=$(openssl rand -hex 32)
POSTGRES_PASSWORD=$(openssl rand -hex 32)
export SERVICE_API_KEY METRICS_API_KEY POSTGRES_PASSWORD
export TEST_KAFKA_BROKERS=172.30.0.10:9092
export TEST_SCYLLA_HOSTS=172.30.0.11
export TEST_REDIS_NODES=172.30.0.21:6379,172.30.0.22:6379,172.30.0.23:6379
export TEST_DATABASE_URL="postgres://postgres:$POSTGRES_PASSWORD@172.30.0.12:5432/iam?sslmode=disable"

compose() { docker compose --file cluster/compose.yaml "$@"; }

go_tests() (
  cd "$1"
  shift
  go test -count=1 -v "$@"
)

elixir_tests() (
  cd ws-gateway && mix deps.get --check-locked && mix test --only real_redis
)

metric() {
  curl --silent --show-error --get http://127.0.0.1:9091/api/v1/query --data-urlencode "query=$1" |
    grep --only-matching '"value":\[[^]]*\]' | cut -d '"' -f 4
}

explain() {
  compose ps --all
  compose logs --tail 20
}

# A service is up only once it has connected to its stores.
services_report() {
  compose up --detach --build
  for _ in {1..60}; do
    if [[ "$(metric 'sum(up)')" == 6 && -n "$(metric 'sum(kafka_consumergroup_lag)')" ]]; then
      return 0
    fi
    sleep 2
  done
  explain
  return 1
}

failed=()
check() {
  local name=$1
  shift
  echo "=== $name"
  if "$@"; then echo "=== $name: passed"; else failed+=("$name"); fi
}

# A failed download must not look like a failed test.
for module in libs/go iam e2e; do (cd "$module" && go mod download); done
trap explain ERR
compose down --volumes --remove-orphans
for setup in topics keyspace redis-cluster; do compose run --rm "$setup"; done
compose up --detach --wait postgres
trap - ERR

check "Kafka, Redis and ScyllaDB clients" go_tests libs/go -run Real ./bus/... ./fanout/... ./chat/...
check "Postgres client" go_tests iam -run Real ./internal/postgres
check "Elixir Redis client" elixir_tests
check "all services as processes" go_tests e2e ./...
check "all services as containers" services_report

docker stats --no-stream --format 'table {{.Name}}\t{{.MemUsage}}\t{{.CPUPerc}}'
if ((${#failed[@]})); then
  printf 'FAILED: %s\n' "${failed[@]}"
  exit 1
fi
echo "ALL PASSED"
