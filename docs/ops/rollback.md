# Rollback

> **Production moves to Hetzner** (`hetzner.md`). Once it has, roll back with
> `gh workflow run deploy-hetzner.yml --ref main -f sha=<full sha>` (or
> `./deploy.sh <api-image> <web-image>` on the server); `deploy.yml` then
> deploys the test environment on CapRover. The CapRover steps below hold
> until the move.

Production is two CapRover apps, `kourassa-api` and `kourassa-web`, each running
an image from GHCR tagged with the full git sha of the commit it was built from:

- `ghcr.io/jadliaissam/kourassa-api:<sha>`
- `ghcr.io/jadliaissam/kourassa-web:<sha>`

Images are built once, by CI's `ops` job, and pushed only after they passed
the stack smoke test; deploys never build (README, Deploy). Rolling back means
redeploying the images of an earlier sha. Nothing is rebuilt. Only commits on
`main`'s first-parent history are deployable (PR images are refused).
Migrations are expand/contract (Roadmap 2.9), so an older API still works on
the newer schema.

## What is live now

```sh
curl -s https://kourassa-web.captain-3.duckdns.org/revision.txt      # API sha
curl -s https://kourassa-web.captain-3.duckdns.org/web-revision.txt  # web sha
```

The shell page at `/` shows both shas.

## Finding the sha to roll back to

- A failed deploy prints the previously deployed shas and the exact rollback
  commands in its log and job summary (Actions -> ci -> the failed run ->
  `deploy / deploy`).
- Each successful deploy's job summary lists the sha it replaced.
- Every commit on `main` after the deploy pipeline landed has images, and
  `ghcr-cleanup.yml` never deletes them (it only prunes images of PR commits
  that never reached `main`):
  `git log --first-parent --format='%H %cs %s' origin/main`.
- The GHCR package pages list every pushed tag: GitHub -> jadliaissam ->
  Packages -> `kourassa-api` / `kourassa-web`, or
  `gh api /user/packages/container/kourassa-api/versions --jq '.[].metadata.container.tags'`.

## Option 1: redeploy through GitHub Actions (preferred)

Runs the same deploy job as a merge (which never builds either): it checks
that the sha is on `main` and both images exist, deploys api then web, waits
until both shas are live and runs `scripts/smoke.sh`.

```sh
gh workflow run deploy.yml --repo jadliaissam/kourassa --ref main -f sha=<full 40-char sha>
gh run watch --repo jadliaissam/kourassa
```

Or in the browser: Actions -> deploy -> Run workflow -> enter the sha.
Deploys never overlap: a rollback waits for a running deploy to finish. GitHub keeps only one *pending* run per concurrency group, so a queued rollback can be replaced by a newer merge's deploy (and vice versa): check the Actions tab after triggering one. Manual runs are only allowed from `main`.

## Option 2: CapRover CLI by hand

When GitHub Actions is unavailable. The app tokens are in CapRover (app ->
Deployment -> App Token) and in the repository secrets
`CAPROVER_APP_TOKEN_API` / `CAPROVER_APP_TOKEN_WEB`.

```sh
export CAPROVER_URL=https://captain.captain-3.duckdns.org
SHA=<full 40-char sha>
npx caprover@2.4.4 deploy --caproverUrl "$CAPROVER_URL" --appToken "$CAPROVER_APP_TOKEN_API" \
  --appName kourassa-api --imageName ghcr.io/jadliaissam/kourassa-api:$SHA
npx caprover@2.4.4 deploy --caproverUrl "$CAPROVER_URL" --appToken "$CAPROVER_APP_TOKEN_WEB" \
  --appName kourassa-web --imageName ghcr.io/jadliaissam/kourassa-web:$SHA
scripts/smoke.sh https://kourassa-web.captain-3.duckdns.org "$SHA"
```

Roll back one app only when only that side is broken; the two shas may differ
afterwards, which the shell page and the smoke script will show.

## After a rollback

`main` still contains the bad commit, so the next merge deploys again. Fix
forward (or revert the commit on `main` through a PR) before merging anything
else.

## Rollback log
| Date | From → to | How | Result |
|---|---|---|---|
| 2026-10-29 | 435e99d → 11d4137 | `gh workflow run deploy.yml -f sha=11d4137…` (run 40950919029) | both shas live in 50 s; then forward to 435e99d (run 40951087386, 54 s) |

## Changing CapRover app settings by API

`POST /api/v2/user/apps/appDefinitions/update` **replaces** the whole app
definition: any field left out is reset. Leaving out `appDeployTokenConfig`
disables the app's deploy token, and the next deploy fails with "Invalid
credentials" (this happened on 2026-10-29 while adding env vars to
`kourassa-api`). When scripting an env change, read the current definition and
send all of it back, then check that the env vars and `appDeployTokenConfig`
are as expected. If a token was reset, re-enable it and update the matching
GitHub secret (`CAPROVER_APP_TOKEN_API` / `CAPROVER_APP_TOKEN_WEB`).
