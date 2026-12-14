#!/bin/sh
# Runs the production images together the way CapRover does (Postgres 17, the
# API under its CapRover service name, nginx in front) on a private Docker
# network, then:
#   1. waits for the API container's own HEALTHCHECK (kourassa -healthcheck,
#      liveness via /livez) to report healthy; the API only listens once the
#      database answered and migrations ran;
#   2. runs scripts/smoke.sh against nginx (its /healthz check includes the
#      database; it also logs in as the seeded throwaway admin, with the API
#      connected as the restricted kourassa_api role);
#   3. restarts the API on the now-migrated database and checks /healthz
#      again (startup migrations are idempotent).
# Containers and the network are removed on exit. Used by the ops job in
# .github/workflows/ci.yml and by `make stack-smoke`.
#
#   scripts/stack-smoke.sh <api-image> <web-image> <expected-sha> [host-port]
set -eu

[ $# -ge 3 ] || { echo "usage: $0 <api-image> <web-image> <expected-sha> [host-port]" >&2; exit 2; }
API_IMAGE=$1
WEB_IMAGE=$2
SHA=$3
PORT=${4:-8088}
BASE=http://localhost:$PORT
HERE=$(cd "$(dirname "$0")" && pwd)

# Throwaway admin seeded into the disposable database; smoke.sh logs in with it.
SMOKE_LOGIN_EMAIL=smoke-admin@example.test
SMOKE_LOGIN_PASSWORD=smoke-admin-password
export SMOKE_LOGIN_EMAIL SMOKE_LOGIN_PASSWORD

NET=kourassa-stack-smoke
DB=srv-captain--kourassa-db
API=srv-captain--kourassa-api # the web image's default API_UPSTREAM host
WEB=kourassa-stack-smoke-web

cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    for c in "$API" "$WEB" "$DB"; do
      echo "--- logs: $c"
      docker logs --tail 80 "$c" 2>&1 || true
    done
  fi
  docker rm -f "$API" "$WEB" "$DB" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  exit "$status"
}
trap cleanup EXIT
trap 'exit 1' INT TERM

docker rm -f "$API" "$WEB" "$DB" >/dev/null 2>&1 || true
docker network rm "$NET" >/dev/null 2>&1 || true
docker network create "$NET" >/dev/null

# Throwaway credentials for this disposable container only. Same shape as
# production: the official image's superuser owns the schema.
docker run -d --name "$DB" --network "$NET" \
  -e POSTGRES_USER=kourassa -e POSTGRES_PASSWORD=smoke -e POSTGRES_DB=kourassa \
  postgres:17-alpine >/dev/null

# The API starts before Postgres is ready on purpose: startup must wait for it.
# A short health interval keeps CI fast; the command is the Dockerfile's.
start_api() {
  docker run -d --name "$API" --network "$NET" --health-interval 2s \
    -e DATABASE_URL="postgres://kourassa:smoke@$DB:5432/kourassa?sslmode=disable" \
    -e API_DATABASE_URL="postgres://kourassa_api:smoke-api@$DB:5432/kourassa?sslmode=disable" \
    -e SEED_ADMIN_EMAIL="$SMOKE_LOGIN_EMAIL" -e SEED_ADMIN_PASSWORD="$SMOKE_LOGIN_PASSWORD" \
    -e COOKIE_SECURE=false -e TRUST_PROXY_HEADERS=true \
    "$API_IMAGE" >/dev/null
}
start_api

docker run -d --name "$WEB" --network "$NET" -p "127.0.0.1:$PORT:80" "$WEB_IMAGE" >/dev/null

wait_healthy() { # container
  i=0
  while [ "$(docker inspect -f '{{.State.Health.Status}}' "$1")" != healthy ]; do
    if [ "$(docker inspect -f '{{.State.Running}}' "$1")" != true ]; then
      echo "FAIL $1 exited" >&2
      return 1
    fi
    i=$((i + 1))
    [ "$i" -le 90 ] || { echo "FAIL $1 not healthy after 90 s" >&2; return 1; }
    sleep 1
  done
  echo "ok   $1 healthy"
}

wait_healthy "$API"
wait_healthy "$WEB"
"$HERE/smoke.sh" "$BASE" "$SHA"

echo "restarting the API on the migrated database"
docker rm -f "$API" >/dev/null
start_api
wait_healthy "$API"
# Field order is not fixed (every line also carries "version"), so match the two separately.
if docker logs "$API" 2>&1 | grep '"msg":"database migrated"' | grep -q '"applied":0,'; then
  echo "ok   second start applied no migrations"
else
  echo "FAIL second start: no 'database migrated' log with 0 applied" >&2
  exit 1
fi
# nginx re-resolves the API name within 10 s (resolver valid=10s).
i=0
until curl -fsS --max-time 5 "$BASE/healthz" >/dev/null 2>&1; do
  i=$((i + 1))
  [ "$i" -le 20 ] || { echo "FAIL /healthz through nginx after the API restart" >&2; exit 1; }
  sleep 1
done
echo "ok   /healthz through nginx after the API restart"
echo "stack-smoke: all checks passed"
