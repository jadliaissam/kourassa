# Rate limits of the public pages and unauthenticated endpoints

SG-T02h (owner, 2026-12-10): every unauthenticated route and page is rate
limited, at two layers. Plan: `docs/plans/SURVEYS-GLOBAL.md` §6b. Operations
and what the app cannot do: [`../ops/rate-limiting.md`](../ops/rate-limiting.md).

## 1. Layers

1. **Edge (web nginx, `web/nginx/default.conf.template`)**: per client IP,
   one `limit_req` zone per class of route plus a `limit_conn` per IP; a
   refusal is `429` with `Retry-After: 5`, and for an API path the API's
   error body `{"error":{"code":"rate_limited",...}}` (pages get a short
   bilingual HTML page). Request bodies are capped per location. The edge
   keys one IPv6 address (nginx has no cheap /64 mask); the API behind it
   keys IPv6 by /64.
2. **API gates (`httpx.Gate`, `authz.Registry.SetPublicGates`)**: a
   per-process ceiling in three classes: the survey links
   (`/public/surveys/...`), the sign-in routes (`/app/auth/...`, password
   forgot and reset, student sign-up: `authz.AuthPaths`) and every other
   public route. Each is a token bucket (rate, burst) plus a cap on requests
   in flight. Past it: `503 rate_limited` with `Retry-After`, before any
   database work. The sign-in class is apart so a queue on the password
   hashes cannot refuse the other routes. Ungated (`authz.Ungated()`): the
   health checks (`/livez`, `/healthz`, `/revision.txt`), logout and the QR
   check-in tickets (a whole class at once; the edge zone and the failure
   limit cover them). Signed-in routes are never gated.
3. **Password hashes**: at most `ARGON2_CONCURRENCY` at once; a request
   waits at most `ARGON2_MAX_WAIT` for a slot, then `503 rate_limited`.
4. **Per-route limiters (`auth.Limiter`)**: sliding windows per IP (an IPv6
   /64), per link, per token, per email address. A refused attempt is never
   recorded, so a block ends when its oldest event leaves the window. Each
   limiter keeps at most `min(RATE_LIMIT_MAX_KEYS, 2 000 000 / limit)` keys
   (at least 100; least recently seen evicted) and sweeps idle keys on a
   timer that runs only while it holds keys.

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
address. The API port is reachable only through the web nginx. Check before
a deploy: `docs/ops/rate-limiting.md`.

## 3. Inventory (route, limits before, limits now)

Edge zones: `auth` 60 r/min burst 30 (conn 50); `public_read` (GET/HEAD)
600 r/min burst 300; `public_write` (other methods) 120 r/min burst 60;
`reports` 60 r/min burst 60; `checkin` 20 r/s burst 300; `cal` 60 r/min
burst 30; `pages` 30 r/s burst 600; `oauth` 600 r/min burst 200 (conn
100; the MCP connector's token, registration and revocation endpoints);
`mcp` 1200 r/min burst 400 (`/mcp`: AI providers share a few addresses;
each professor's own quotas are counted in Postgres behind it);
`mcp_files` 60 r/min burst 30 (`/mcp/files/`, the exports' one-time
links). Gates: "auth" 50 r/s, burst 200, 256 in
flight; "surveys" 50 r/s, burst 100, 32 in flight; "other" 50 r/s, burst
200, 64 in flight.

| Route | Before | Now (edge / gate / API) |
|---|---|---|
| `GET /livez`, `/healthz`, `/revision.txt` | none | none (deploy and health checks) |
| `POST /app/auth/login` (professors, admins, students) | 10 attempts/min per IP | `auth`, body 64k / auth / 30 failures/min per IP (a success gives its attempt back); 10 failures per (email, IP) per 15 min, 50 per email across IPs, each then 429 to the window's end; known and unknown addresses alike; a success clears the email's count and its IP's, a password reset the email's; progressive delay from the email's 4th failure: 250 ms doubling to 2 s |
| `POST /app/auth/logout`, `/app/auth/reauth`, `/app/auth/impersonation/stop` | none (reauth: failures per session) | none / ungated (logout) or signed-in / unchanged |
| `POST /app/auth/google/start` | 10/min per IP | `auth` / auth / 60/min per IP |
| `GET /app/auth/google/callback` | 10/min per IP | `auth` / auth / `LOGIN_RATE_PER_MIN` per IP |
| `GET /public/auth/providers` | none | `public_read` / other / none |
| `POST /public/password/forgot` | 5/min per IP; 1 email per account per min | `public_write` / auth / unchanged + 5/h per (email, IP) and 20/h per email (known or unknown alike) |
| `POST /public/password/reset` | 5/min per IP | `public_write` / auth / unchanged |
| `POST /public/classes/lookup` (join by code) | 10/min per IP | `public_write` / other / 10/min per IP |
| `POST /public/students/signup` | 10/min per IP | `public_write` / auth / unchanged + 5/h per (email, IP) and 20/h per email, taken just before the code email (given back if no account is made) |
| `POST /public/email/verify` | 10/min per IP | `public_write` / other / unchanged |
| `POST /public/invites/lookup`, `/accept` | 30/min per IP | `public_write` / other / unchanged |
| `POST /public/contact` | 3/h per IP, 100/day | `public_write` / other / unchanged |
| `POST /public/reports` (CSP) | 30/min per IP, 600/min | `reports`, body 64k / other / unchanged |
| `POST /public/attendance/tickets` | 60 failures/min per IP | `checkin`, body 16k / ungated / unchanged |
| `GET /cal/{file}` | 60/h per feed, 300/h per IP | `cal`, conn 10 / other / unchanged |
| `GET /public/surveys/{token}` | 60/min per IP, 600/min per link | `public_read`, conn 20 / surveys / unchanged + 20 distinct unknown or closed tokens per IP per min, then every public survey request from the IP is refused (429, no database work) |
| `POST /public/surveys/{token}/responses` | 10/min per IP, 120/min per link, used-token cap | `public_write`, body 320k / surveys / unchanged + 60/min per link of a global survey + the unknown-token budget |
| `GET /.well-known/oauth-protected-resource[/mcp]`, `/.well-known/oauth-authorization-server` (MCP) | - | `public_read` / other / none (CORS, `OPTIONS` preflight alike) |
| `POST`, `GET`, `DELETE /mcp` (MCP endpoint) | - | `mcp`, conn 50, body 1m / other / the professor's quotas in Postgres (`docs/specs/mcp.md` "Rate limiting") and 120 requests a minute per professor |
| `GET /mcp/files/{token}` (MCP exports) | - | `mcp_files`, conn 50, body 16k / other / one read per link |
| `GET /oauth/authorize` (MCP) | - | `auth`, conn 50, body 16k / other / `OAUTH_AUTHORIZE_PER_IP_MIN` (60) per IP |
| `POST /oauth/token` (MCP) | - | `oauth`, conn 100, body 32k / other / `OAUTH_TOKEN_PER_IP_MIN` (600) per IP, then a process ceiling of `OAUTH_TOKEN_GLOBAL_PER_SEC` (100/s, burst 500; over it 503) |
| `POST /oauth/register` (MCP, DCR) | - | `oauth`, conn 100, body 32k / other / `OAUTH_REGISTER_PER_IP_HOUR` (300) per IP, then `OAUTH_REGISTER_GLOBAL_PER_SEC` (5/s, burst 25) |
| `POST /oauth/revoke` (MCP) | - | `oauth`, conn 100, body 32k / other / `OAUTH_REVOKE_PER_IP_MIN` (600) per IP, then `OAUTH_REVOKE_GLOBAL_PER_SEC` (50/s, burst 250) |
| SPA entry points (`/`, `/login`, `/join`, `/s/{token}`, `/reset`, `/c/{id}`...) | none | `pages`, conn 30 / - / - |
| `/assets/`, `/theme-init.js`, `/favicon.svg`, `/robots.txt` | none | none (static) |

Signed-in routes (`/app/...`, `/app/ws`) keep their own limits and are not
listed.

## 4. Settings (API, `backend/.env.example`)

| Variable | Default | Meaning |
|---|---|---|
| `LOGIN_RATE_PER_MIN` | 30 | failed sign-ins (and Google callbacks) per IP per min |
| `LOGIN_EMAIL_FAILURES`, `LOGIN_EMAIL_WINDOW` | 10, 15m | failed sign-ins per (email, IP) per window |
| `LOGIN_EMAIL_ALL_IPS_FAILURES` | 50 | failed sign-ins per email across IPs per window |
| `LOGIN_FAILURE_DELAY_MAX_MS` | 2000 | longest progressive delay (0: none) |
| `EMAIL_REQUEST_PER_HOUR`, `EMAIL_REQUEST_PER_IP_HOUR` | 20, 5 | forgot-password and sign-up requests per email, and per (email, IP) |
| `SIGNUP_RATE_PER_MIN` | 10 | class lookup, sign-up, verification link per IP |
| `GOOGLE_START_RATE_PER_MIN` | 60 | Google sign-in starts per IP |
| `AUTH_RATE_PER_SEC`, `AUTH_BURST`, `AUTH_MAX_INFLIGHT` | 50, 200, 256 | gate of the sign-in routes |
| `ARGON2_MAX_WAIT` | 5s | wait for a password-hash slot |
| `PUBLIC_RATE_PER_SEC`, `PUBLIC_BURST`, `PUBLIC_MAX_INFLIGHT` | 50, 200, 64 | gate of the other public routes |
| `SURVEY_PUBLIC_RATE_PER_SEC`, `SURVEY_PUBLIC_BURST`, `SURVEY_PUBLIC_MAX_INFLIGHT` | 50, 100, 32 | gate of the public survey routes |
| `SURVEY_PUBLIC_SUBMIT_GLOBAL_PER_LINK_MIN` | 60 | answers per min through a global survey's link |
| `SURVEY_PUBLIC_MISS_PER_IP_MIN` | 20 | distinct unknown or closed survey tokens per IP per min |
| `RATE_LIMIT_MAX_KEYS` | 100000 | keys per in-memory limiter (lowered for large per-key limits) |
| `OAUTH_AUTHORIZE_PER_IP_MIN` | 60 | MCP authorization requests per IP per min |
| `OAUTH_TOKEN_PER_IP_MIN`, `OAUTH_REVOKE_PER_IP_MIN` | 600, 600 | MCP token and revocation requests per IP per min |
| `OAUTH_REGISTER_PER_IP_HOUR` | 300 | MCP client registrations (DCR) per IP per hour |
| `OAUTH_TOKEN_GLOBAL_PER_SEC`, `OAUTH_REVOKE_GLOBAL_PER_SEC`, `OAUTH_REGISTER_GLOBAL_PER_SEC` | 100, 50, 5 | per-process ceiling of each endpoint (burst: 5 s worth), past the per-IP window |

The older settings (`RESET_RATE_PER_MIN`, `INVITE_LOOKUP_RATE_PER_MIN`,
`CONTACT_RATE_PER_HOUR`, `REPORT_RATE_PER_MIN`, `CALENDAR_FEED_*`,
`SURVEY_PUBLIC_READ_*`, `SURVEY_PUBLIC_SUBMIT_*`) are unchanged. The edge
zones are constants in the nginx template; change them there.

## 5. What a refusal reveals, and lockout

Nothing about accounts or tokens. The per-email counters are keyed by an
HMAC (per-process random key) of the trimmed, lower-cased address and count
a known and an unknown address alike; the unknown-token budget refuses every
public survey request of the IP, a live token included.

Lockout: one IP that fails 10 times on an address is refused for that
address only, from that IP, until its oldest failure is 15 minutes old.
Locking an address out for everyone takes 50 failures in 15 minutes from
any number of IPs (below that the answers only slow down); the lockout ends
15 minutes after its oldest failure, a successful sign-in from elsewhere or
a password reset clears the address's count, and Google sign-in still works.
A person who keeps an address locked must keep sending failures from many
IPs; the edge and gate limits bound that rate.

## 6. Tests

- `internal/auth/ratelimit_test.go`: window, burst, bounded memory
  (eviction, timestamp cap), timer sweep, `Reset`, progressive delay, reset
  clearing an address, bounded wait for a hash slot.
- `internal/httpx/gate_test.go`: token bucket, in-flight cap,
  `Retry-After` on every 429 and 503.
- `internal/auth/throttle_test.go`: per-email throttle across IPs and its
  clearing on success; per (email, IP) throttle; failures-only per-IP
  limit; known and unknown addresses answered alike; forgot per (email, IP)
  and per email.
- `internal/surveys/limits_test.go`: distinct unknown-token budget (a
  repeated token counts once; no queries once refused), global per-link
  ceiling.
- `internal/server/gates_test.go`: a flood of the survey and sign-in routes
  is refused while another public route, a signed-in request, `/healthz`
  and logout are served.
- `scripts/nginx-check.sh` (`make nginx-check`): `nginx -t` on the rendered
  template, a burst ends in `429 rate_limited` with `Retry-After`, the
  static files and logout are not limited.
