#!/bin/sh
# Checks the web image's nginx config without building the image (SG-T02h):
# renders web/nginx/default.conf.template the way the image entrypoint does,
# runs `nginx -t`, then starts nginx and checks the edge rate limits answer
# 429 rate_limited with a Retry-After once a zone's burst is spent, and that
# the static files and logout are not limited.
#
#   scripts/nginx-check.sh            (needs docker)
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
NGINX_DIR=$(cd "$HERE/../web/nginx" && pwd)
case "$(uname -s)" in MINGW*|MSYS*) NGINX_DIR=$(cd "$NGINX_DIR" && pwd -W) ;; esac
IMAGE=${NGINX_IMAGE:-nginx:1.30-alpine}
NAME=kourassa-nginx-check

# 1. Syntax: the entrypoint renders the template only when the command is nginx.
MSYS_NO_PATHCONV=1 docker run --rm \
  -e NGINX_ENVSUBST_FILTER='API_UPSTREAM|NGINX_LOCAL_RESOLVERS|FILES_ORIGIN|VIDEO_FRAME_SRC' \
  -e NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 \
  -e API_UPSTREAM=http://127.0.0.1:9 -e FILES_ORIGIN= -e VIDEO_FRAME_SRC="'none'" \
  -v "$NGINX_DIR/default.conf.template:/etc/nginx/templates/default.conf.template:ro" \
  -v "$NGINX_DIR/security.conf:/etc/nginx/snippets/security.conf:ro" \
  -v "$NGINX_DIR/proxy.conf:/etc/nginx/snippets/proxy.conf:ro" \
  "$IMAGE" sh -c 'rm -f /etc/nginx/conf.d/default.conf; /docker-entrypoint.sh nginx -t' >/dev/null 2>&1 \
  || { echo "FAIL nginx -t" >&2; MSYS_NO_PATHCONV=1 docker run --rm -e NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 -e API_UPSTREAM=http://127.0.0.1:9 -e FILES_ORIGIN= -e VIDEO_FRAME_SRC="'none'" -e NGINX_ENVSUBST_FILTER='API_UPSTREAM|NGINX_LOCAL_RESOLVERS|FILES_ORIGIN|VIDEO_FRAME_SRC' -v "$NGINX_DIR/default.conf.template:/etc/nginx/templates/default.conf.template:ro" -v "$NGINX_DIR/security.conf:/etc/nginx/snippets/security.conf:ro" -v "$NGINX_DIR/proxy.conf:/etc/nginx/snippets/proxy.conf:ro" "$IMAGE" sh -c 'rm -f /etc/nginx/conf.d/default.conf; /docker-entrypoint.sh nginx -t' >&2; exit 1; }
echo "ok   nginx -t"

# 2. Behaviour: a burst of public reads from one address ends in 429.
docker rm -f "$NAME" >/dev/null 2>&1 || true
trap 'docker rm -f "$NAME" >/dev/null 2>&1 || true' EXIT
MSYS_NO_PATHCONV=1 docker run -d --name "$NAME" \
  -e NGINX_ENVSUBST_FILTER='API_UPSTREAM|NGINX_LOCAL_RESOLVERS|FILES_ORIGIN|VIDEO_FRAME_SRC' \
  -e NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 \
  -e API_UPSTREAM=http://127.0.0.1:9 -e FILES_ORIGIN= -e VIDEO_FRAME_SRC="'none'" \
  -v "$NGINX_DIR/default.conf.template:/etc/nginx/templates/default.conf.template:ro" \
  -v "$NGINX_DIR/security.conf:/etc/nginx/snippets/security.conf:ro" \
  -v "$NGINX_DIR/proxy.conf:/etc/nginx/snippets/proxy.conf:ro" \
  "$IMAGE" sh -c 'rm -f /etc/nginx/conf.d/default.conf; mkdir -p /usr/share/nginx/html; echo ok > /usr/share/nginx/html/index.html; exec /docker-entrypoint.sh nginx -g "daemon off;"' >/dev/null
sleep 2
out=$(docker exec "$NAME" sh -c '
  i=0; while [ $i -lt 500 ]; do
    curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1/public/surveys/x; i=$((i+1))
  done | sort | uniq -c
  curl -s -D - -o /tmp/body http://127.0.0.1/public/surveys/x | tr -d "\r" | grep -i "^retry-after:"
  cat /tmp/body
  i=0; while [ $i -lt 1500 ]; do
    curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1/join; i=$((i+1))
  done | sort | uniq -c
  echo "exempt favicon $(curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1/favicon.svg)"
  i=0; while [ $i -lt 100 ]; do
    curl -s -o /dev/null -w "%{http_code}\n" -X POST http://127.0.0.1/app/auth/logout; i=$((i+1))
  done | sort | uniq -c | sed "s/^/logout /"')
echo "$out" | grep -q ' 429$' || { echo "FAIL no 429 past the public burst" >&2; echo "$out" >&2; exit 1; }
echo "$out" | grep -qi '^retry-after: ' || { echo "FAIL 429 without Retry-After" >&2; echo "$out" >&2; exit 1; }
echo "$out" | grep -q '"code":"rate_limited"' || { echo "FAIL 429 without the rate_limited code" >&2; echo "$out" >&2; exit 1; }
[ "$(echo "$out" | grep -c ' 429$')" -ge 2 ] || { echo "FAIL no 429 past the pages burst" >&2; echo "$out" >&2; exit 1; }
echo "$out" | grep -q '^exempt favicon 429' && { echo "FAIL /favicon.svg is limited" >&2; exit 1; }
echo "$out" | grep -q '^logout .* 429$' && { echo "FAIL logout is limited" >&2; echo "$out" >&2; exit 1; }
echo "ok   edge limits answer 429 rate_limited with Retry-After; static files and logout are not limited"
