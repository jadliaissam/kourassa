#!/bin/sh
# Post-deploy smoke test against the public web origin (nginx in front of the
# API). POSIX sh + curl. Reports every failed check, then exits 1 if any.
#
#   scripts/smoke.sh <base-url> <expected-sha>
#   scripts/smoke.sh https://kourassa-web.captain-3.duckdns.org 0123abc...
set -u

[ $# -eq 2 ] || { echo "usage: $0 <base-url> <expected-sha>" >&2; exit 2; }
BASE=${1%/}
SHA=$2

TMP=$(mktemp -d) || exit 1
trap 'rm -rf "$TMP"' EXIT INT TERM
FAILS=0

ok() { echo "ok   $*"; }
fail() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }

# fetch PATH: body -> $TMP/body, headers -> $TMP/headers, status -> $CODE
fetch() {
  CODE=$(curl -sS --max-time 15 -o "$TMP/body" -D "$TMP/headers" -w '%{http_code}' "$BASE$1") || CODE=000
}

# header NAME: value of the response header NAME (case-insensitive), CR stripped
header() {
  tr -d '\r' < "$TMP/headers" | grep -i "^$1:" | tail -n 1 | cut -d: -f2- | sed 's/^ *//'
}

fetch /healthz
if [ "$CODE" = 200 ] && grep -q '"status" *: *"ok"' "$TMP/body"; then
  ok "/healthz"
else
  fail "/healthz: HTTP $CODE, body: $(head -c 200 "$TMP/body")"
fi

for f in revision.txt web-revision.txt; do
  fetch "/$f"
  got=$(tr -d '[:space:]' < "$TMP/body")
  if [ "$CODE" = 200 ] && [ "$got" = "$SHA" ]; then
    ok "/$f = $SHA"
  else
    fail "/$f: HTTP $CODE, '$(printf '%s' "$got" | head -c 80)', want '$SHA'"
  fi
done

check_html() { # PATH
  fetch "$1"
  if [ "$CODE" = 200 ] && header Content-Type | grep -qi 'text/html' && grep -q 'id="root"' "$TMP/body"; then
    ok "$1 serves the SPA"
  else
    fail "$1: HTTP $CODE, Content-Type '$(header Content-Type)', app root missing"
  fi
}
check_html /
check_html /smoke/deep/link

# /app/* must reach the API (JSON 404), never fall through to the SPA.
fetch /app/smoke-not-found
if [ "$CODE" != 000 ] && ! header Content-Type | grep -qi 'text/html'; then
  ok "/app/* reaches the API"
else
  fail "/app/*: HTTP $CODE, Content-Type '$(header Content-Type)' (expected the API, not the SPA)"
fi

fetch /
csp=$(header Content-Security-Policy)
case $csp in
  *"default-src 'self'"*"frame-ancestors 'none'"*) ok "Content-Security-Policy" ;;
  *) fail "Content-Security-Policy: '$csp'" ;;
esac
case $(header Strict-Transport-Security) in
  *max-age=*) ok "Strict-Transport-Security" ;;
  *) fail "Strict-Transport-Security missing" ;;
esac
if [ "$(header X-Content-Type-Options)" = nosniff ]; then ok "X-Content-Type-Options"; else fail "X-Content-Type-Options: '$(header X-Content-Type-Options)'"; fi
if [ -n "$(header Referrer-Policy)" ]; then ok "Referrer-Policy"; else fail "Referrer-Policy missing"; fi
case $(header Cache-Control) in
  *no-cache*) ok "index.html is no-cache" ;;
  *) fail "Cache-Control on /: '$(header Cache-Control)'" ;;
esac

if [ "$FAILS" -gt 0 ]; then
  echo "smoke: $FAILS check(s) failed against $BASE"
  exit 1
fi
echo "smoke: all checks passed against $BASE"
