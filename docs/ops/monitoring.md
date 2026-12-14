# Logs and monitoring (Grafana Cloud)

Kourassa ships its logs and metrics to a Grafana Cloud stack through a
Grafana Alloy agent on the Hetzner server. Everything is ready in the repo and
**off until you create the stack and add `alloy.env` on the server**. Without
it nothing is sent anywhere and the app behaves as before.

## What is collected

| Source | What | How |
| --- | --- | --- |
| API logs | one JSON line per event (`log/slog`), with `level`, `version`, and per request `request_id`, `route`, `account_id`, `role` | Alloy reads the container's stdout |
| API access log | `http request` lines: method, route pattern, status, duration, bytes, `slow` | same; `LOG_ACCESS` |
| Browser errors | uncaught errors, failed API calls (5xx, network), route errors, logged by the API as `browser error` / `browser warn` with `source=web` | `POST /public/client-logs` |
| API metrics | traffic, latency, errors, in-flight requests, websockets, DB pool and size, jobs, Go runtime, CPU and memory, version | `/metrics` on `:9100`, internal network only |
| Server | CPU, load, memory, disk space and I/O, network, pressure | Alloy's node exporter |
| Containers | CPU, memory, network per compose service | Alloy's cAdvisor |

Never logged: request or response bodies, query strings, passwords, tokens,
client IP addresses, names or emails. An account appears only as its id.
Browser paths lose their query strings, and ids and tokens in them become
`:id`, `:n` and `:token`.

Each response carries an `X-Request-Id` header (the web nginx sets it, the API
keeps it, or makes one). A browser report of a failed call includes it as
`api_request_id`, so the browser line and the API's own lines can be joined:
`{service="api"} | json | request_id="<id>"`.

## Turning it on

1. **Create a Grafana Cloud stack** (free plan) at grafana.com.
2. **Create an access policy token**: Administration > Users and access >
   Cloud access policies > Create access policy, with the scopes
   `metrics:write` and `logs:write` only, then Add token. Copy it once.
3. **Note the endpoints**: on the stack's page (grafana.com > My account >
   your stack), open Details for Prometheus and for Loki. Each shows a URL
   and a user (a number).
4. **On the server**, as the deploy user:

   ```sh
   cd /opt/kourassa
   install -m 600 /dev/null alloy.env
   nano alloy.env   # fill it as deploy/hetzner/alloy.env.example shows
   ./deploy.sh      # starts the alloy service next to the others
   docker compose logs --tail 50 alloy   # no errors expected
   ```

   `alloy.env`:

   ```sh
   GRAFANA_CLOUD_TOKEN=glc_...
   GRAFANA_CLOUD_PROM_URL=https://prometheus-prod-XX-....grafana.net/api/prom/push
   GRAFANA_CLOUD_PROM_USER=1234567
   GRAFANA_CLOUD_LOKI_URL=https://logs-prod-XXX.grafana.net/loki/api/v1/push
   GRAFANA_CLOUD_LOKI_USER=7654321
   KOURASSA_ENV=production
   ```

5. **Import the dashboard**: in Grafana, Dashboards > New > Import, upload
   `deploy/grafana/kourassa-dashboard.json`, and pick the stack's Prometheus
   and Loki data sources (`grafanacloud-...-prom` and `-logs`).

To turn it off, remove `alloy.env` and run `docker compose --profile
monitoring stop alloy` (the next deploy does not start it again).

The test stack (CapRover) sends nothing. To monitor it too, run Alloy there
with the same config and `KOURASSA_ENV=test`; the dashboard's Environment menu
then switches between the two.

## Free tier budget

The free plan allows about 10,000 active series, 50 GB of logs a month and 14
days of retention.

- **Metrics: about 1,500 to 2,500 series.** Routes are labelled by their
  pattern (`/app/classes/{id}`), never the real path; status is a class
  (`2xx`, `4xx`, `5xx`); unknown paths share one `unmatched` label; the
  latency histogram is per area (app, public, mcp, oauth, calendar, other),
  not per route. Alloy keeps only the node and container metrics the
  dashboard uses, scraped once a minute.
- **Logs: a few GB a month at school traffic.** The web nginx's successful
  lines are dropped before upload (the API logs those requests already), and
  `/livez`, `/healthz` and `/revision.txt` are logged only when they fail.
  A browser sends at most 30 reports per page load, repeated errors once with
  a count, and the API takes 12 a minute per address (`CLIENT_LOG_RATE_PER_MIN`)
  and 600 a minute in all.

If the usage page in Grafana Cloud nears a limit:

| Lever | Effect |
| --- | --- |
| `LOG_ACCESS=errors` in `api.env` | access lines only for 4xx, 5xx and slow requests (biggest saving) |
| `LOG_LEVEL=warn` | drops info lines too |
| `CLIENT_LOGS=false` | the browser reports endpoint accepts and discards |
| `scrape_interval` in `alloy/config.alloy` | 60s to 120s halves the samples |

## Settings (API)

All optional; names also in `backend/.env.example`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `LOG_ACCESS` | `all` | `all`, `errors` (4xx, 5xx, slow), `off` |
| `LOG_SLOW` | `1s` | a request slower than this is logged as a warning |
| `DEPLOY_ENV` | empty | `env` label on `kourassa_build_info` |
| `METRICS_ADDR` | empty (off) | address of the metrics listener, e.g. `:9100`; never expose it publicly |
| `CLIENT_LOGS` | `true` | accept browser reports |
| `CLIENT_LOG_RATE_PER_MIN` | `12` | browser reports per address per minute |
| `APP_VERSION` | from the image | release number; images get it from `web/package.json` at build |

## Useful queries

- Errors in the last hour: `{job="kourassa", service="api", level="ERROR"} | json`
- One request end to end: `{service="api"} | json | request_id="..."`
- Slow requests: `{service="api"} |= "http request" | json | slow="true"`
- Browser errors by page: `sum by (page) (count_over_time({service="api"} |= "browser " | json | source="web" [1h]))`
- 5xx rate: `sum(rate(kourassa_http_requests_total{status="5xx"}[5m]))`

Alerts are not set up. Good first ones in Grafana Alerting: `kourassa_up` or
`kourassa_db_up` at 0 for 2 minutes, 5xx share above 5% for 10 minutes, disk
used above 85%.
