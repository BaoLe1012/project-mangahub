#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
if [[ ! -f .env ]]; then
  (umask 077
   printf 'JWT_SECRET=%s\nADMIN_KEY=%s\n' "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env)
fi
set -a
source .env
set +a
: "${JWT_SECRET:?Set JWT_SECRET in .env}"
: "${ADMIN_KEY:?Set ADMIN_KEY in .env}"
mkdir -p bin
go build -o bin/ ./cmd/backend ./cmd/catalog
bin/catalog &
catalog_pid=$!
backend_pid=""
cleanup() {
  kill "$catalog_pid" 2>/dev/null || true
  if [[ -n "$backend_pid" ]]; then kill "$backend_pid" 2>/dev/null || true; fi
  wait || true
}
trap cleanup EXIT
trap 'exit 0' INT TERM
sleep 1
kill -0 "$catalog_pid"
bin/backend &
backend_pid=$!
wait "$backend_pid"
