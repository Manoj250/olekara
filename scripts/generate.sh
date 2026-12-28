#!/usr/bin/env bash
set -euo pipefail

readonly api=../../contracts/api
readonly OAPI_CODEGEN=github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0

cd "$(dirname "$0")/../libs/go"
# Another Go version compresses the embedded spec into different bytes.
GOTOOLCHAIN="go$(awk '$1 == "go" { print $2 }' go.mod)"
export GOTOOLCHAIN

generate() {
  go run "$OAPI_CODEGEN" --config "$api/codegen/$1.yaml" "$api/$2.yaml"
}

generate common common
generate iam iam
generate iam-internal iam-internal
generate iam-client iam-internal
generate gateway gateway
generate ops ops

cd ../../contracts/proto
buf generate

cd ../../iam
sqlc generate
