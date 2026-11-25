#!/bin/sh
# Post-deploy smoke test against the public web origin (nginx in front of the
# API). POSIX sh + curl. Reports every failed check, then exits 1 if any.
#
#   scripts/smoke.sh <base-url> <expected-sha>
#   scripts/smoke.sh https://kourassa-web.captain-3.duckdns.org 0123abc...
#
# With SMOKE_LOGIN_EMAIL and SMOKE_LOGIN_PASSWORD set it also logs in through
# the web origin, reads /app/me and logs out. The deploy job leaves them unset
# (no credentials in CI); stack-smoke.sh sets throwaway ones.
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

# /public/* reaches the API (not the SPA): an unknown invite token is a JSON 404.
CODE=$(curl -sS --max-time 15 -o "$TMP/body" -D "$TMP/headers" -w '%{http_code}' -X POST \
  -H 'Content-Type: application/json' --data '{"token":"smoke-not-a-token"}' "$BASE/public/invites/lookup") || CODE=000
if [ "$CODE" = 404 ] && grep -q '"invite_not_found"' "$TMP/body"; then
  ok "/public/ reaches the API"
else
  fail "POST /public/invites/lookup: HTTP $CODE, body: $(head -c 120 "$TMP/body")"
fi

# /app/* must reach the API (JSON 404), never fall through to the SPA.
fetch /app/smoke-not-found
if [ "$CODE" != 000 ] && ! header Content-Type | grep -qi 'text/html'; then
  ok "/app/* reaches the API"
else
  fail "/app/*: HTTP $CODE, Content-Type '$(header Content-Type)' (expected the API, not the SPA)"
fi

# ws_upgrade [COOKIE]: the status line of a WebSocket upgrade of /app/ws -> $CODE.
# A 101 leaves the socket open, so curl is cut off after a few seconds.
ws_upgrade() {
  : > "$TMP/headers"
  curl -sS --http1.1 --max-time 4 -o /dev/null -D "$TMP/headers" \
    -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' \
    -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' ${1:+-H "Cookie: $1"} "$BASE/app/ws?v=1" 2>/dev/null || true
  CODE=$(tr -d '\r' < "$TMP/headers" | grep '^HTTP/' | tail -n 1 | cut -d' ' -f2)
  CODE=${CODE:-000}
}

# The browser report receiver (M8-T09) answers through /public/.
CODE=$(printf '[]' | curl -sS --max-time 15 -o /dev/null -w '%{http_code}' -H 'Content-Type: application/reports+json' --data-binary @- "$BASE/public/reports") || CODE=000
if [ "$CODE" = 204 ]; then ok "POST /public/reports reaches the API"; else fail "POST /public/reports: HTTP $CODE (want 204)"; fi

# The socket reaches the API through the proxy: without a session, 401.
ws_upgrade
if [ "$CODE" = 401 ]; then ok "/app/ws reaches the API (401 without a session)"; else fail "/app/ws without a session: HTTP $CODE (want 401)"; fi

# Login journey: cookie flags, /app/me with the cookie, logout ends the session.
if [ -n "${SMOKE_LOGIN_EMAIL:-}" ] && [ -n "${SMOKE_LOGIN_PASSWORD:-}" ]; then
  CODE=$(printf '{"email":"%s","password":"%s"}' "$SMOKE_LOGIN_EMAIL" "$SMOKE_LOGIN_PASSWORD" |
    curl -sS --max-time 15 -o "$TMP/body" -D "$TMP/headers" -w '%{http_code}' \
      -H 'Content-Type: application/json' --data-binary @- "$BASE/app/auth/login") || CODE=000
  # The session cookie (M8-T09): __Host-kourassa_session when Secure (https),
  # kourassa_session over plain http.
  cookie=$(tr -d '\r' < "$TMP/headers" | grep -i -E '^set-cookie: (__Host-)?kourassa_session=[^;]' | head -n 1 | cut -d: -f2- | sed 's/^ *//')
  value=${cookie%%;*}
  if [ "$CODE" = 200 ] && [ -n "${value#*=}" ]; then
    ok "POST /app/auth/login (${value%%=*})"
  else
    fail "POST /app/auth/login: HTTP $CODE, cookie '${value%%=*}'"
  fi
  case $cookie in *HttpOnly*) ok "session cookie is HttpOnly" ;; *) fail "session cookie lacks HttpOnly" ;; esac
  case $cookie in *SameSite=Lax*) ok "session cookie is SameSite=Lax" ;; *) fail "session cookie lacks SameSite=Lax" ;; esac
  case $BASE in
    https://*)
      case $cookie in *Secure*) ok "session cookie is Secure" ;; *) fail "session cookie lacks Secure" ;; esac
      case $value in __Host-kourassa_session=*) ok "session cookie is __Host-kourassa_session" ;; *) fail "session cookie is '${value%%=*}', want __Host-kourassa_session" ;; esac
      ;;
  esac
  me() { CODE=$(curl -sS --max-time 15 -o "$TMP/body" -w '%{http_code}' -H "Cookie: $value" "$BASE/app/me") || CODE=000; }
  me
  if [ "$CODE" = 200 ] && grep -q '"kind"' "$TMP/body"; then ok "GET /app/me with the session"; else fail "GET /app/me: HTTP $CODE"; fi
  ws_upgrade "$value"
  if [ "$CODE" = 101 ]; then ok "/app/ws upgrades with the session"; else fail "/app/ws with the session: HTTP $CODE (want 101)"; fi
  CODE=$(curl -sS --max-time 15 -o /dev/null -D "$TMP/headers" -w '%{http_code}' -X POST -H "Cookie: $value" "$BASE/app/auth/logout") || CODE=000
  if [ "$CODE" = 204 ]; then ok "POST /app/auth/logout"; else fail "POST /app/auth/logout: HTTP $CODE"; fi
  # M8-T09 (privacy/privacy): logout clears the site's cache and storage.
  if [ "$(header Clear-Site-Data)" = '"cache", "storage"' ]; then ok "logout sends Clear-Site-Data"; else fail "logout Clear-Site-Data: '$(header Clear-Site-Data)'"; fi
  me
  if [ "$CODE" = 401 ]; then ok "session is dead after logout"; else fail "GET /app/me after logout: HTTP $CODE (want 401)"; fi
fi

fetch /
csp=$(header Content-Security-Policy)
case $csp in
  *"default-src 'self'"*"frame-ancestors 'none'"*) ok "Content-Security-Policy" ;;
  *) fail "Content-Security-Policy: '$csp'" ;;
esac
# frame-src (M2-T05): the video players only, never a wildcard.
frame_src=$(printf '%s' "$csp" | tr ';' '\n' | sed -n 's/^ *frame-src //p')
case " $frame_src " in
  *"*"*|*" https: "*|*" http: "*|"  ") fail "CSP frame-src is open: '$frame_src'" ;;
  *"https://www.youtube-nocookie.com"*) ok "CSP frame-src lists the video players only ($frame_src)" ;;
  *) fail "CSP frame-src misses the video players: '$frame_src'" ;;
esac
# Trusted Types (M8-T09 + UX9-T05 pdfjs-worker), enforced, with the allowed
# policies and the report receiver.
case $csp in
  *"require-trusted-types-for 'script'"*"trusted-types sanitize-html dompurify pdfjs-worker;"*"report-to csp-endpoint"*) ok "CSP enforces Trusted Types (sanitize-html, dompurify, pdfjs-worker)" ;;
  *) fail "CSP Trusted Types directives missing: '$csp'" ;;
esac
if [ -n "$(header Content-Security-Policy-Report-Only)" ]; then fail "a Report-Only CSP is left: '$(header Content-Security-Policy-Report-Only)'"; else ok "no Report-Only CSP"; fi
# CSP reports only: no `default` endpoint (deprecation and crash reports).
if [ "$(header Reporting-Endpoints)" = 'csp-endpoint="/public/reports"' ]; then ok "Reporting-Endpoints"; else fail "Reporting-Endpoints: '$(header Reporting-Endpoints)'"; fi
if [ "$(header Cross-Origin-Opener-Policy)" = same-origin-allow-popups ]; then ok "Cross-Origin-Opener-Policy"; else fail "Cross-Origin-Opener-Policy: '$(header Cross-Origin-Opener-Policy)'"; fi
if [ "$(header Cross-Origin-Resource-Policy)" = same-origin ]; then ok "Cross-Origin-Resource-Policy"; else fail "Cross-Origin-Resource-Policy: '$(header Cross-Origin-Resource-Policy)'"; fi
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
