#!/usr/bin/env bash
# The one way the loop's agents check Go, web and deploy config. A full run covers what CI's two
# Linux jobs run (deploy.yml: test and deploy-config), except govulncheck, against a throwaway
# Postgres of the loop's own and with every app setting unset, so nothing here can reach a real
# API, mailbox or database.
#
#   scripts/test.sh                                   everything (the only run that counts as a pass)
#   scripts/test.sh --go ./internal/jobs -run Push    one narrowed `go test`, with its arguments
#   scripts/test.sh --web                             the web typecheck and build only
#   scripts/test.sh --config                          the deploy config check only
#   LOOP_DB_PORT=5440 scripts/test.sh                 if 5439 is taken on this machine
#
# The last line is always the verdict: "== all checks passed", "== partial run passed ...", or
# "== checks failed at: <step>". Full Go output goes to .loop/go-test.json; only failures are shown.
set -euo pipefail
cd "$(dirname "$0")/.."

usage="usage: scripts/test.sh [--go <go test arguments> | --web | --config]"
mode=full
case "${1:-}" in
  "") ;;
  --go) mode=go; shift; [ "$#" -gt 0 ] || { echo "$usage" >&2; exit 2; } ;;
  --web) mode=web; [ "$#" -eq 1 ] || { echo "$usage" >&2; exit 2; } ;;
  --config) mode=config; [ "$#" -eq 1 ] || { echo "$usage" >&2; exit 2; } ;;
  *) echo "$usage" >&2; exit 2 ;;
esac

step="start"
verdict_on_failure() {
  local rc=$?
  [ "$rc" -eq 0 ] || echo "== checks failed at: ${step}"
  exit "$rc"
}
trap verdict_on_failure EXIT

# CI sets none of the app's settings. A developer's shell may have sourced .env (docs/local-dev.md
# says to), and a real key in the environment is the one thing that could turn a test into a call.
while IFS= read -r name; do
  unset "$name"
done < <(sed -n 's/^\([A-Z][A-Z0-9_]*\)=.*/\1/p' .env.example)
unset CF_VIABILITY_DSN

mkdir -p .loop
log=.loop/go-test.json
db_container=concertfinder-loop-db
db_port="${LOOP_DB_PORT:-5439}"

need() {
  for tool in "$@"; do
    command -v "$tool" >/dev/null || { echo "scripts/test.sh: $tool is not installed" >&2; false; }
  done
}

# The same image and credentials as deploy.yml's service. Its own container, not docker-compose.yml's
# db: that one holds the dev database and shares host port 5433 with other projects. Data is in
# memory, so it costs nothing to lose.
start_db() {
  local running
  running="$(docker inspect -f '{{.State.Running}}' "$db_container" 2>/dev/null || true)"
  case "$running" in
    true) ;;
    false) docker start "$db_container" >/dev/null ;;
    *) docker run -d --name "$db_container" \
         -e POSTGRES_USER=test -e POSTGRES_PASSWORD=test -e POSTGRES_DB=test \
         -p "127.0.0.1:${db_port}:5432" --tmpfs /var/lib/postgresql/data \
         postgres:16-alpine >/dev/null ;;
  esac
  # Over TCP on purpose: while the image initialises it runs a temporary server that answers only
  # on the socket, and then restarts.
  local tries=0
  until docker exec "$db_container" pg_isready -q -h 127.0.0.1 -U test; do
    tries=$((tries + 1))
    [ "$tries" -lt 60 ] || { echo "scripts/test.sh: $db_container did not become ready" >&2; false; }
    sleep 1
  done
  local published
  published="$(docker port "$db_container" 5432/tcp | head -1 | sed 's/.*://')"
  export TEST_DATABASE_URL="postgres://test:test@127.0.0.1:${published}/test?sslmode=disable"
}

# CI starts from an empty database every time, and so does a full run: a migration edited during a
# task must not pass because its first draft is still applied.
fresh_db() {
  docker exec "$db_container" psql -q -U test -d postgres \
    -c 'DROP DATABASE IF EXISTS test WITH (FORCE)' -c 'CREATE DATABASE test' >/dev/null 2>&1
}

# JSON into a log, then only the failures and a count on screen. The summary also fails a run whose
# database tests were skipped or in which nothing ran; both look like a pass otherwise.
run_go_tests() {
  local ok=0
  go test -json -count=1 "$@" >"$log" 2>&1 || ok=1
  python3 -B scripts/go-test-summary.py "$log" || ok=1
  [ "$ok" -eq 0 ]
}

check_web() {
  step="web install"
  if [ ! -f web/node_modules/.package-lock.json ] || \
     [ web/package-lock.json -nt web/node_modules/.package-lock.json ]; then
    echo "== web install"; npm --prefix web ci --no-audit --no-fund >/dev/null
  fi
  step="web typecheck"; echo "== web typecheck"; npm --prefix web run --silent lint
  step="web build";     echo "== web build";     npm --prefix web run --silent build >/dev/null
}

check_config() {
  step="deploy config"; echo "== deploy config"; ./scripts/check-deploy-config.sh
}

step="required tools"
case "$mode" in
  web) need npm ;;
  config) need docker ;;
  go) need go docker python3 ;;
  full) need go gofmt docker npm python3 ;;
esac

case "$mode" in
  web) check_web ;;
  config) check_config ;;
  go)
    step="database"; start_db
    step="go test $*"; echo "== go test $*"; run_go_tests "$@"
    ;;
  full)
    step="gofmt"; echo "== gofmt"
    unformatted="$(gofmt -l ./cmd ./internal)"
    if [ -n "$unformatted" ]; then echo "gofmt needed on:"; echo "$unformatted"; false; fi
    step="go vet";   echo "== go vet";   go vet ./...
    step="go build"; echo "== go build"; go build ./...
    step="database"; start_db; fresh_db
    step="go test";  echo "== go test";  run_go_tests ./...
    check_web
    check_config
    ;;
esac

if [ "$mode" = full ]; then
  echo "== all checks passed"
else
  echo "== partial run passed (not a full pass)"
fi
