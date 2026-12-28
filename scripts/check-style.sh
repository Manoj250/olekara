#!/usr/bin/env bash
set -euo pipefail

git ls-files -z --cached --others --exclude-standard -- \
  '*.go' '*.ex' '*.exs' '*.sh' '*.sql' '*.cql' '*.proto' '*.yml' '*.yaml' \
  '*Dockerfile' '*Makefile' ':!*.gen.go' ':!*.pb.go' ':!*.pb.ex' |
  xargs -0r awk '
    function fail(why) { printf "%s:%d: %s\n", FILENAME, FNR, why; bad = 1 }
    FNR == 1 { previous = 0 }
    FNR == 401 { fail("file longer than 400 lines") }
    /(^|[ \t])\/\*/ || /^[ \t]*@(module|type)?doc[ \t]+(~[sS])?"""/ { fail("block comment") }
    {
      directive = /^[ \t]*(#!|\/\/(go:|nolint)|# (credo:|hadolint |shellcheck |syntax=))/
      comment = /^[ \t]*(\/\/|#|-- )/ && !directive
    }
    comment && previous { fail("comment longer than one line") }
    { previous = comment }
    END { exit bad }
  '

unlisted=0
while read -r name; do
  grep -q "\`$name\`" docs/settings.md || {
    echo "docs/settings.md: $name is missing"
    unlisted=1
  }
done < <(git grep --untracked -hoP \
  '(?:env\.(?:Text|List|Number|Duration)|kinds\(env,|Settings\.\w+|fetch_env!)\(?\s*"\K[A-Z_]+' \
  -- '*.go' '*.exs' ':!*_test.*' | sort -u)
exit "$unlisted"
