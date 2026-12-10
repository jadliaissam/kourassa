#!/usr/bin/env bash
# The whole Playwright suite, mail-catcher journeys included, against an
# isolated stack on this machine (ROADMAP 2.9 rule 1): a fresh database on
# the dev Postgres, the API with MAILER=dir, and the production web build.
# Its own ports and database, so a dev server already running is left alone.
# Usage: make e2e-local [ARGS="tests/students.spec.ts"]
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
api_port=${E2E_API_PORT:-8090}
web_port=${E2E_WEB_PORT:-4190}
ai_port=${E2E_AI_PORT:-8199}
google_port=${E2E_GOOGLE_PORT:-8198}
db=kourassa_e2e
work=$(mktemp -d)
mkdir -p "$work/mail"
rev=$(git -C "$root" rev-parse --short HEAD)
compose=(docker compose -f "$root/docker-compose.dev.yml")
pids=()

cleanup() {
  for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done
  rm -rf "$work"
}
trap cleanup EXIT

"${compose[@]}" up -d --wait >/dev/null
"${compose[@]}" exec -T minio sh -c \
  'mc alias set local http://localhost:9000 kourassa-dev kourassa-dev-secret >/dev/null && mc mb --ignore-existing local/kourassa-files' >/dev/null
"${compose[@]}" exec -T postgres psql -q -U kourassa -d kourassa -c "DROP DATABASE IF EXISTS $db WITH (FORCE)" -c "CREATE DATABASE $db"

(cd "$root/backend" && go build -o "$work/kourassa" ./cmd/kourassa && go build -o "$work/aifake" ./cmd/aifake && go build -o "$work/fakegoogle" ./cmd/fakegoogle)
(cd "$root/web" && VITE_REVISION=$rev npm run build >/dev/null)

# A long revision (the shell check wants hex), and login and invite-link
# limits the suite's many sign-ins and invites from one IP do not hit. Plain
# http: the session cookie keeps its plain name (kourassa_session).
# E2E_COOKIE_SECURE=true runs the suite with the production cookie
# (__Host-kourassa_session, Secure): Chromium takes a Secure cookie from
# http://localhost (M8-T09).
# The fake AI provider (M9-T02c) for the key test: an OpenAI-compatible key
# with base URL $ai_url, and every Anthropic and Gemini key (their hosts
# replaced by $ai_origin, M9-T03), reach it over plain http on loopback, which only
# AI_ALLOW_INSECURE_LOCAL allows, and the server refuses that flag with the
# production cookie: with E2E_COOKIE_SECURE=true the AI journeys skip it.
# A monthly limit of 20 (the cap check of m9.spec.ts reaches it in seconds; no
# professor of the suite makes that many) and 100 a minute (so the per-minute
# limit does not come first).
ai_url=""
ai_origin=""
insecure_ai=false
# The fake Google provider (cmd/fakegoogle): GOOGLE_ISSUER_URL is refused with
# the production cookie too, so Google sign-in is then off and its journey skips.
google_url=""
google_id=""
if [ "${E2E_COOKIE_SECURE:-false}" != true ]; then
  "$work/aifake" -addr "127.0.0.1:$ai_port" >"$work/aifake.log" 2>&1 &
  pids+=($!)
  ai_origin="http://127.0.0.1:$ai_port"
  ai_url="$ai_origin/v1"
  insecure_ai=true
  # Up before the suite (any answer: it says 404 to a GET); a taken port fails here, with its log.
  for _ in $(seq 1 20); do
    [ "$(curl -s -o /dev/null -w '%{http_code}' "$ai_url/up")" = 404 ] && break
    sleep 0.5
  done
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$ai_url/up")" = 404 ] || { cat "$work/aifake.log"; exit 1; }
  "$work/fakegoogle" -addr "127.0.0.1:$google_port" >"$work/fakegoogle.log" 2>&1 &
  pids+=($!)
  google_url="http://127.0.0.1:$google_port"
  google_id=e2e-google
  for _ in $(seq 1 20); do
    [ "$(curl -s -o /dev/null -w '%{http_code}' "$google_url/jwks")" = 200 ] && break
    sleep 0.5
  done
  [ "$(curl -s -o /dev/null -w '%{http_code}' "$google_url/jwks")" = 200 ] || { cat "$work/fakegoogle.log"; exit 1; }
fi

PORT=$api_port REVISION=$(git -C "$root" rev-parse HEAD) LOGIN_RATE_PER_MIN=1000 INVITE_LOOKUP_RATE_PER_MIN=1000 LOGIN_EMAIL_FAILURES=1000 LOGIN_FAILURE_DELAY_MAX_MS=0 EMAIL_REQUEST_PER_HOUR=1000 EMAIL_REQUEST_PER_IP_HOUR=1000 LOGIN_EMAIL_ALL_IPS_FAILURES=1000 SIGNUP_RATE_PER_MIN=1000 GOOGLE_START_RATE_PER_MIN=1000 AUTH_RATE_PER_SEC=1000 AUTH_BURST=2000 PUBLIC_RATE_PER_SEC=1000 PUBLIC_BURST=2000 PUBLIC_MAX_INFLIGHT=256 SURVEY_PUBLIC_RATE_PER_SEC=1000 SURVEY_PUBLIC_BURST=2000 \
  COOKIE_SECURE=${E2E_COOKIE_SECURE:-false} \
  MAILER=dir MAILER_DIR="$work/mail" PUBLIC_BASE_URL="http://localhost:$web_port" \
  SEED_ADMIN_EMAIL=e2e-admin@e2e.test SEED_ADMIN_PASSWORD=e2e-admin-password \
  DATABASE_URL="postgres://kourassa:kourassa@localhost:5432/$db?sslmode=disable" \
  S3_ENDPOINT=http://localhost:9000 S3_BUCKET=kourassa-files S3_ACCESS_KEY_ID=kourassa-dev S3_SECRET_ACCESS_KEY=kourassa-dev-secret \
  AI_KEYRING="1:$(openssl rand -base64 32)" AI_ALLOW_INSECURE_LOCAL=$insecure_ai \
  AI_MONTHLY_REQUESTS=20 AI_RATE_PER_MINUTE=100 \
  AI_ANTHROPIC_BASE_URL="$ai_origin" AI_GEMINI_BASE_URL="$ai_origin" \
  GOOGLE_CLIENT_ID="$google_id" GOOGLE_CLIENT_SECRET="$google_id" GOOGLE_ISSUER_URL="$google_url" \
  "$work/kourassa" >"$work/api.log" 2>&1 &
pids+=($!)
(cd "$root/web" && VITE_API_PROXY="http://localhost:$api_port" exec npx vite preview --port "$web_port" --strictPort >"$work/web.log" 2>&1) &
pids+=($!)

for _ in $(seq 1 60); do
  [ "$(curl -s -o /dev/null -w '%{http_code}' "http://localhost:$web_port/app/me")" = 401 ] && break
  sleep 1
done
[ "$(curl -s -o /dev/null -w '%{http_code}' "http://localhost:$web_port/app/me")" = 401 ] || { tail -20 "$work/api.log"; exit 1; }

cd "$root/e2e"
# shellcheck disable=SC2086 # ARGS is a list of Playwright arguments
PUBLIC_BASE_URL="http://localhost:$web_port" E2E_ADMIN_EMAIL=e2e-admin@e2e.test E2E_ADMIN_PASSWORD=e2e-admin-password \
  E2E_MAIL_DIR="$work/mail" E2E_AI_FAKE_URL="$ai_url" E2E_GOOGLE_FAKE_URL="$google_url" npx playwright test ${ARGS:-}
