#!/usr/bin/env bash
# Mockup next to the running dev app, for the UX redesign (UX0-T02). Dev-only.
# Usage: make ux-compare SCREEN=Main ROUTE=/classes/<id> [VARIANT=rtl|dark]
# Needs, first: `make db-up`, `make seed` (or `make seed-ux` once UX0-T03 lands) and `make dev`
# (app on :5173); and `npm ci` in e2e/ once (Playwright and its Chromium).
# Env: UX_BASE_URL (default http://localhost:5173), UX_EMAIL / UX_PASSWORD (the seeded professor).
# Output: docs/ui-redesign/shots/<SCREEN>/<SCREEN>[-variant]-{1440,390}.png (mockup left, app right).
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
screen=${1:?usage: ux-compare.sh <Artboard> <route> [rtl|dark]}
route=${2:?usage: ux-compare.sh <Artboard> <route> [rtl|dark]}
variant=${3:-}
base=${UX_BASE_URL:-http://localhost:5173}

[ -d "$root/e2e/node_modules/@playwright" ] || { echo "run 'npm ci' in e2e/ first" >&2; exit 1; }
[ -f "$root/docs/ui-redesign/mockups/$screen.dc.html" ] || { echo "no artboard $screen (see docs/ui-redesign/mockups/)" >&2; exit 1; }
curl -fsS -o /dev/null "$base/healthz" || { echo "the dev app is not answering on $base: run 'make db-up seed dev' first" >&2; exit 1; }

args=("$screen" "$route" --base "$base")
[ -n "$variant" ] && args+=(--variant "$variant")
[ -n "${UX_EMAIL:-}" ] && args+=(--email "$UX_EMAIL")
[ -n "${UX_PASSWORD:-}" ] && args+=(--password "$UX_PASSWORD")
# Mobile artboards are 390 wide only, desktop ones 1440 wide only: the harness draws both widths anyway.
node "$root/docs/ui-redesign/compare.mjs" "${args[@]}"
