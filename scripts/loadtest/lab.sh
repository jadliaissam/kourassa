#!/usr/bin/env bash
# The lab load test (M4-T09c) against a staging-sized local stack: a
# fresh database on the dev Postgres, the API built from this checkout with
# production defaults (DB_MAX_CONNS 10; the sweepers, labs.close_due included) and
# GOMAXPROCS=${LOADTEST_PROCS:-2} (the VPS's vCPUs). Prints the JSON report
# and writes it to docs/perf/ when OUT is set. The photos go to the dev
# MinIO's test bucket (LOADTEST_S3_BUCKET, kourassa-test by default; created
# if missing, never emptied: a 2-hour run leaves about 3.6 GB there).
# Usage: make loadtest-lab [ARGS="-n 60 -duration 2h"] [OUT=docs/perf/…json]
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
port=${LOADTEST_API_PORT:-8093}
db=kourassa_load_lab
work=$(mktemp -d)
compose=(docker compose -f "$root/docker-compose.dev.yml")
pid=

cleanup() {
  [ -n "$pid" ] && kill "$pid" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

"${compose[@]}" up -d --wait >/dev/null
bucket=${LOADTEST_S3_BUCKET:-kourassa-test}
"${compose[@]}" exec -T minio sh -c \
  "mc alias set local http://localhost:9000 kourassa-dev kourassa-dev-secret >/dev/null && mc mb --ignore-existing local/$bucket" >/dev/null
"${compose[@]}" exec -T postgres psql -q -U kourassa -d kourassa -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" -c "CREATE DATABASE $db"
url="postgres://kourassa:kourassa@localhost:5432/$db?sslmode=disable"

(cd "$root/backend" && go build -o "$work/kourassa" ./cmd/kourassa)
GOMAXPROCS=${LOADTEST_PROCS:-2} PORT=$port REVISION=loadtest COOKIE_SECURE=false MAILER=dir MAILER_DIR="$work" \
  PUBLIC_BASE_URL="http://localhost:$port" DATABASE_URL="$url" \
  S3_ENDPOINT=http://localhost:9000 S3_BUCKET="$bucket" S3_ACCESS_KEY_ID=kourassa-dev S3_SECRET_ACCESS_KEY=kourassa-dev-secret \
  "$work/kourassa" >"$work/api.log" 2>&1 &
pid=$!
for _ in $(seq 1 60); do
  curl -sf "http://localhost:$port/healthz" >/dev/null && break
  sleep 1
done
curl -sf "http://localhost:$port/healthz" >/dev/null || { tail -20 "$work/api.log"; exit 1; }

cd "$root/scripts/loadtest/lab"
# shellcheck disable=SC2086 # ARGS is a list of flags
go run . -base "http://localhost:$port" -db "$url" -pid "$pid" ${OUT:+-out "$root/$OUT"} ${ARGS:-}
