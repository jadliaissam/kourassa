# Production on Hetzner, test on CapRover

| Branch | Environment | Where | Workflow |
|---|---|---|---|
| `main` | production | Hetzner server, `/opt/kourassa` (Docker Compose + Caddy) | `deploy-hetzner.yml` |
| `test` | test | CapRover, `test.kourassa.online` | `deploy.yml` |

Both deploy the `kourassa-{api,web}:<sha>` images that `ci.yml`'s `ops` job
pushed after its smoke test. Neither builds.

## The Hetzner server

Ubuntu 24.04, key-only SSH with fail2ban, `ufw` allowing 22, 80 and 443,
2 GB swap, unattended security upgrades. Docker publishes ports past `ufw`:
only Caddy publishes any (80, 443); Postgres, the API and the web nginx stay
on the internal Compose network.

`/opt/kourassa` (owner `deploy`, in the `docker` group, so its key is
effectively a root key):

| File | From | Holds |
|---|---|---|
| `compose.yml`, `Caddyfile`, `deploy.sh` | copied by every deploy from `deploy/hetzner/` | the stack |
| `.env` (600) | by hand, once | `POSTGRES_PASSWORD`, `KOURASSA_API_DB_PASSWORD`, `PUBLIC_BASE_URL`, `SITE_ADDRESS` |
| `api.env` (600) | by hand | the other API settings (`MAILER`, `SMTP_*`, `S3_*`, `GOOGLE_*`, `AI_*`, ...), names in `backend/.env.example` |
| `web.env` | by hand | `FILES_ORIGIN`, `VIDEO_FRAME_SRC` |
| `images.env` | written by `deploy.sh` | the images running now |

By hand on the server, as `deploy`:

```sh
cd /opt/kourassa
./deploy.sh                      # start again with the current images
docker compose --env-file .env --env-file images.env ps
docker compose --env-file .env --env-file images.env logs --tail 100 api
docker compose --env-file .env --env-file images.env exec db pg_dump -U kourassa -Fc kourassa > kourassa-$(date +%F).dump
```

## GitHub settings

Environment `production` (used by `deploy-hetzner.yml`):

- secret `HETZNER_SSH_KEY`: the deploy user's private key
- secret `HETZNER_KNOWN_HOSTS`: `ssh-keyscan -t ed25519 <host>` output, checked
  against the server's own fingerprint
- var `HETZNER_HOST`: the server's address
- var `PUBLIC_BASE_URL`: `https://www.kourassa.online`

Environment `test` (used by `deploy.yml`): var `PUBLIC_BASE_URL` =
`https://test.kourassa.online`; the CapRover secrets (`CAPROVER_URL`,
`CAPROVER_APP_TOKEN_API`, `CAPROVER_APP_TOKEN_WEB`) and, if the apps are not
`kourassa-api` / `kourassa-web`, vars `CAPROVER_APP_API` / `CAPROVER_APP_WEB`.
Repository-level values are used where an environment sets none.

## Moving production from CapRover to Hetzner

Not on an exam day or the evening before (`exam-day.md`).

1. Fill `/opt/kourassa/.env` (`PUBLIC_BASE_URL=https://www.kourassa.online`,
   `SITE_ADDRESS=kourassa.online, www.kourassa.online`), `api.env` and
   `web.env` from the CapRover apps' settings.
2. Stop writes: put the CapRover `kourassa-api` app at 0 instances.
3. Dump the CapRover database (`pg_dump -Fc`), copy it to the Hetzner server,
   start only `db` there (`docker compose ... up -d db`) and `pg_restore` it.
4. Point the `kourassa.online` and `www` DNS records at the Hetzner server
   (Cloudflare, proxied, SSL "Full (strict)").
5. Merge to `main` (or run `deploy-hetzner.yml` by hand with the live sha).
   Caddy gets its certificates; the deploy waits for both shas and runs
   `scripts/smoke.sh`.
6. Check client IPs as in `rate-limiting.md`.

Then the CapRover apps become the test environment: give `kourassa-web` the
domain `test.kourassa.online` (with HTTPS), add the DNS record, and from then
on merges to `test` deploy there. Their database is still a copy of
production: replace or anonymise it before sharing test access.
