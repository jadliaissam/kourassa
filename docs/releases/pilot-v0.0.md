# pilot-v0.0 — Day-1 pipeline

- **Tag:** `pilot-v0.0` (points to the commit that adds this note; the deployed image tag is that commit's sha)
- **Live:** 2026-10-29 at https://kourassa-web.captain-3.duckdns.org
- **Tasks:** M0-T01 (repo scaffold, PR checks), M0-T02 (deploy pipeline)

## What changed
- A shell page shows the deployed web and API versions.
- Every merge to `main` is tested, built into two images (GHCR), deployed to CapRover (captain-3), verified by `/revision.txt` + `/web-revision.txt` polling and `scripts/smoke.sh`, then checked by Playwright against the live site.
- Manual redeploy of any earlier sha (rollback): `docs/ops/rollback.md`.

## Operator notes
- CapRover apps: `kourassa-api` (internal, port 8080), `kourassa-web` (public, HTTPS), `kourassa-db` (Postgres 17, not used by the API yet).
- No migrations. `kourassa-api` env already holds `CHANGE_ME` placeholders for R2, SMTP and Google (used from M0-T09 on).
- Known deviations: gzip only (no brotli); temporary URL until a domain is bought.

## Demo checklist
- [x] Open the URL: both versions equal the latest `main` sha.
- [x] Red CI blocks the deploy (the deploy job runs only when `ci-ok` succeeded).
- [ ] Rollback to the previous sha performed once and recorded in `docs/ops/rollback.md`.
