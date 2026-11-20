# UI redesign: comparing the mockups with the app

Dev-only tooling (UX0-T02). Nothing here is part of the web bundle.

## Setup (once per session)
1. `npm ci` in `e2e/` (Playwright and its Chromium; the harness reuses it).
2. `make db-up`, `make seed` (`make seed-ux` after UX0-T03), then `make dev` (app on :5173).
   The harness signs in as the seeded professor `nadia@kourassa.local` / `kourassa-local`.

## Render an artboard alone
`node docs/ui-redesign/render.mjs Main --out /tmp/main.png`

Drops the canvas runtime (`support.js` and the `text/x-dc` script), substitutes `{{accent}}`
(`--accent '#0F766E'`), fixes the viewport to the artboard's `$preview` (override with `--width`,
`--height`), `--rtl` flips `dir`, `--full` captures the full page. It warns if Inter did not load and
prints console errors. Fonts come from the artboards' Google Fonts link, so it needs network.

## Compare with the app
`make ux-compare SCREEN=Main ROUTE='/workspace/{org}/classes/{class}' [VARIANT=rtl|dark]`

`ROUTE` is an app path; `{org}` and `{class}` stand for the professor's first organization and first
class (ids are random per seed). Output, under `docs/ui-redesign/shots/<SCREEN>/`:
`<SCREEN>[-variant]-1440.png` and `-390.png` (mockup left, app right), plus `.mockup.png` and
`.app.png` halves. Env: `UX_BASE_URL`, `UX_EMAIL`, `UX_PASSWORD`. `scripts/ux-compare.sh` calls
`compare.mjs` (`--sizes 1440x900,390x844` to change the widths).

Variants: `rtl` sets the Arabic locale in the app and `dir=rtl` on the artboard; `dark` sets the app's
dark theme (the mockups are light only, so the artboard stays light: compare against the light one).

## Limits
- The mockups are fixed: desktop artboards are drawn at 1440 and mobile ones at 390. Comparing a desktop
  artboard at 390 (or the reverse) only shows how the page reflows.
- Data differs until UX0-T03's seed. The artboard's QR code is a canvas-internal blob and shows as a
  broken image.
- The app screenshot is the viewport (1440x900, 390x844), not the full page; the mobile mockup is full height.
- Console errors of the app are printed, not fatal (the pre-login 401 is expected).
- `shots/` is git-ignored; a task that wants its pairs in the repo uses `git add -f`.
