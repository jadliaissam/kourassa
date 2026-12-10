# Rate limits of the public pages and unauthenticated endpoints

SG-T02h (owner, 2026-12-10): every unauthenticated route and page is rate
limited, at two layers. Plan: `docs/plans/SURVEYS-GLOBAL.md` §6b. Operations
and what the app cannot do: [`../ops/rate-limiting.md`](../ops/rate-limiting.md).

## 1. Layers

1. **Edge (web nginx, `web/nginx/default.conf.template`)**: per client IP,
   one `limit_req` zone per class of route plus a `limit_conn` per IP; a
   refusal is `429` with `Retry-After: 30`, and for an API path the API's
   error body `{"error":{"code":"rate_limited",...}}` (pages get a short
   bilingual HTML page). Request bodies are capped per location.
2. **API gates (`httpx.Gate`, `authz.Registry.SetPublicGates`)**: a
   per-process ceiling on all public routes together, in two classes:
   `/public/surveys/...` and every other public route. Each is a token bucket
   (rate, burst) plus a cap on requests in flight. Past it: `503
   rate_limited` with `Retry-After`, before any database work. The health
   checks (`/livez`, `/healthz`, `/revision.txt`) and logout are
   `authz.Ungated()`. Signed-in routes are never gated, so a flood of the
   public routes does not starve the app.
3. **Per-route limiters (`auth.Limiter`)**: per IP (an IPv6 /64), per link,
   per token, per email address. Each limiter keeps at most
   `RATE_LIMIT_MAX_KEYS` keys (least recently seen evicted) and sweeps idle
   keys on a timer that runs only while it holds keys.

Every API `429` and `503` carries `Retry-After` (the limiter's wait, else
60 s for a 429 and 5 s for a 503) and the code `rate_limited` (the AI
assistant's own quota keeps `ai_rate_limited`). The web shows "Trop de
demandes. Réessayez dans N s." (`errors.rateLimitedIn`, fr/ar) on the login
page and the public survey page when a wait is given.

## 2. Client IP

CapRover's front nginx terminates TLS and appends the client to
`X-Forwarded-For`. The web nginx trusts that header only from the private
swarm ranges (`set_real_ip_from` 10/8, 172.16/12, 192.168/16,
`real_ip_recursive on`): it takes the right-most address that is not one of
those, so a client-written `X-Forwarded-For` entry is never picked. The web
nginx then sends `X-Real-IP: $remote_addr` to the API, which reads it only
with `TRUST_PROXY_HEADERS=true` (`auth.ClientIP`); otherwise the socket
address. The API port is reachable only through the web nginx.

## 3. Inventory (route, limits before, limits now)

Edge zones: `auth` 60 r/min burst 30; `public_read` (GET/HEAD) 120 r/min
burst 60; `public_write` (other methods) 30 r/min burst 20; `checkin` 20 r/s
burst 300; `cal` 60 r/min burst 30; `pages` 10 r/s burst 100. Gates: "other"
50 r/s, burst 200, 64 in flight; "surveys" 50 r/s, burst 100, 32 in flight.

| Route | Before | Now (edge / gate / API) |
|---|---|---|
| `GET /livez`, `/healthz`, `/revision.txt` | none | none (deploy and health checks; ungated) |
| `POST /app/auth/login` (professors, admins, students) | 10/min per IP | `auth`, conn 10, body 64k / other / 10/min per IP; 10 failures per email per 15 min (any IP, known or unknown address alike), then 429 to the window's end; progressive delay of a failure answer from the 4th: 250 ms doubling to 2 s |
| `POST /app/auth/logout` | none | `auth` / ungated / none |
| `POST /app/auth/google/start` | 10/min per IP | `auth` / other / 10/min per IP |
| `GET /app/auth/google/callback` | 10/min per IP (login limiter) | `auth` / other / unchanged |
| `GET /public/auth/providers` | none | `public_read` / other / none |
| `POST /public/password/forgot` | 5/min per IP; 1 email per account per min | `public_write` / other / unchanged + 5/h per email address (any IP, known or unknown alike) |
| `POST /public/password/reset` | 5/min per IP | `public_write` / other / unchanged |
| `POST /public/classes/lookup` (join by code) | 10/min per IP | `public_write` / other / unchanged |
| `POST /public/students/signup` | 10/min per IP | `public_write` / other / unchanged + 5/h per email address |
| `POST /public/email/verify` | 10/min per IP | `public_write` / other / unchanged |
| `POST /public/invites/lookup`, `/accept` | 30/min per IP | `public_write` / other / unchanged |
| `POST /public/contact` | 3/h per IP, 100/day | `public_write` / other / unchanged |
| `POST /public/reports` (CSP) | 30/min per IP, 600/min | `public_write` / other / unchanged |
| `POST /public/attendance/tickets` | 60 failures/min per IP | `checkin`, body 16k / other / unchanged |
| `GET /cal/{file}` | 60/h per feed, 300/h per IP | `cal`, conn 10 / other / unchanged |
| `GET /public/surveys/{token}` | 60/min per IP, 600/min per link | `public_read`, conn 20 / surveys / unchanged + 20 unknown or closed tokens per IP per min, then every public survey request from the IP is refused (429, no database work) |
| `POST /public/surveys/{token}/responses` | 10/min per IP, 120/min per link, used-token cap | `public_write`, body 320k / surveys / unchanged + 60/min per link of a global survey + the unknown-token budget |
| SPA entry points (`/`, `/login`, `/join`, `/s/{token}`, `/reset`, `/c/{id}`...) | none | `pages`, conn 30 / - / - |
| `/assets/` (hashed static files) | none | none (static, cached a year) |

Signed-in routes (`/app/...`, `/app/ws`) keep their own limits and are not
listed.

## 4. Settings (API, `backend/.env.example`)

| Variable | Default | Meaning |
|---|---|---|
| `LOGIN_RATE_PER_MIN` | 10 | sign-in, Google, student routes per IP per min |
| `LOGIN_EMAIL_FAILURES`, `LOGIN_EMAIL_WINDOW` | 10, 15m | failed sign-ins per email address per window |
| `LOGIN_FAILURE_DELAY_MAX_MS` | 2000 | longest progressive delay (0: none) |
| `EMAIL_REQUEST_PER_HOUR` | 5 | forgot-password and sign-up requests per address |
| `PUBLIC_RATE_PER_SEC`, `PUBLIC_BURST`, `PUBLIC_MAX_INFLIGHT` | 50, 200, 64 | gate of the public routes other than surveys |
| `SURVEY_PUBLIC_RATE_PER_SEC`, `SURVEY_PUBLIC_BURST`, `SURVEY_PUBLIC_MAX_INFLIGHT` | 50, 100, 32 | gate of the public survey routes |
| `SURVEY_PUBLIC_SUBMIT_GLOBAL_PER_LINK_MIN` | 60 | answers per min through a global survey's link |
| `SURVEY_PUBLIC_MISS_PER_IP_MIN` | 20 | unknown or closed survey tokens per IP per min |
| `RATE_LIMIT_MAX_KEYS` | 100000 | keys per in-memory limiter |

The older settings (`RESET_RATE_PER_MIN`, `INVITE_LOOKUP_RATE_PER_MIN`,
`CONTACT_RATE_PER_HOUR`, `REPORT_RATE_PER_MIN`, `CALENDAR_FEED_*`,
`SURVEY_PUBLIC_READ_*`, `SURVEY_PUBLIC_SUBMIT_*`) are unchanged. The edge
zones are constants in the nginx template; change them there.

## 5. What a refusal reveals

Nothing about accounts or tokens. The per-email counters are keyed by an
HMAC (per-process random key) of the trimmed, lower-cased address and count
a known and an unknown address alike; the unknown-token budget refuses every
public survey request of the IP, a live token included.

A deliberate trade-off: someone who knows a professor's address can make
its sign-in refuse for up to `LOGIN_EMAIL_WINDOW`; Google sign-in and the
password reset still work, and the window is short.

## 6. Tests

- `internal/auth/ratelimit_test.go`: window, burst, bounded memory
  (eviction), timer sweep, progressive delay.
- `internal/httpx/gate_test.go`: token bucket, in-flight cap,
  `Retry-After` on every 429 and 503.
- `internal/auth/throttle_test.go`: per-email throttle across IPs; known and
  unknown addresses answered alike; forgot per address.
- `internal/surveys/limits_test.go`: unknown-token budget (no queries once
  refused), global per-link ceiling.
- `internal/server/gates_test.go`: a flood of public routes is refused while
  a signed-in request, `/healthz` and logout are served.
- `scripts/nginx-check.sh`: `nginx -t` on the rendered template, then a burst
  ends in `429 rate_limited` with `Retry-After`.
