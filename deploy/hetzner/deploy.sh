#!/bin/sh
# Runs on the Hetzner server, in /opt/kourassa, as the deploy user (in the
# docker group). Called by .github/workflows/deploy-hetzner.yml after it
# copied compose.yml, Caddyfile, alloy/config.alloy and this script; also
# usable by hand.
#
#   ./deploy.sh <api-image> <web-image>   pull and start these images
#   ./deploy.sh                           start again with the images in images.env
#
# The GHCR login (stdin, GHCR_USER) is used for the pull only, then removed.
set -eu
cd "$(dirname "$0")"

[ -f .env ] || { echo "deploy.sh: /opt/kourassa/.env is missing (see compose.yml)" >&2; exit 1; }

if [ $# -ge 2 ]; then
  printf 'API_IMAGE=%s\nWEB_IMAGE=%s\n' "$1" "$2" > images.env.new
  mv images.env.new images.env
fi
[ -f images.env ] || { echo "deploy.sh: no images given and no images.env" >&2; exit 1; }

# Monitoring (alloy, to Grafana Cloud) runs only once alloy.env is in place.
if [ -f alloy.env ]; then
  COMPOSE_PROFILES=monitoring
else
  COMPOSE_PROFILES=
fi
export COMPOSE_PROFILES

compose() { docker compose --env-file .env --env-file images.env "$@"; }

if [ -n "${GHCR_USER:-}" ]; then
  docker login ghcr.io -u "$GHCR_USER" --password-stdin >/dev/null
  trap 'docker logout ghcr.io >/dev/null 2>&1 || true' EXIT
fi

compose config --quiet
compose pull --quiet
# API first (it runs the migrations), then the rest.
compose up -d --wait --wait-timeout 480 db api
compose up -d --remove-orphans
docker image prune -f --filter "until=168h" >/dev/null || true
compose ps
