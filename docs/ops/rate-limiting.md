# Rate limiting and floods

What Kourassa does against request floods, what it cannot do, and what the
owner can configure. The full route table: `docs/specs/rate-limits.md`.

## What the app does

- **Web nginx (edge)**: per client IP, separate zones for sign-in
  (`/app/auth/`), the public API (`/public/`, reads and writes apart), QR
  check-in, the calendar feeds (`/cal/`) and the page entry points; a cap on
  connections per IP and on request bodies. Refusals are `429` with
  `Retry-After`.
- **API**: a per-process ceiling on all unauthenticated routes (503 past
  it, before any database work) so the signed-in app keeps its database
  connections; per-IP, per-link and per-email limits; in-memory limiters
  bounded in size.

## What it cannot do

A real volumetric DDoS (many thousands of addresses, or traffic that fills
the server's network link) cannot be stopped by the app or by its nginx:
the packets already reached the VPS, used its bandwidth and CPU, and every
refusal still costs a TLS handshake at CapRover's nginx. Per-IP limits do
not help against a botnet, and the per-process ceilings then protect the
signed-in app only by refusing the public pages to everyone.

That protection belongs in front of the domain: a CDN or proxy such as
**Cloudflare** (free plan: DDoS mitigation, "Under Attack" mode, WAF rate
limiting rules, bot fight mode), or the host's own anti-DDoS. Recommended
before a global survey is shared widely.

## If a proxy such as Cloudflare is put in front

The web nginx would then see the proxy's addresses as the client, and every
visitor would share one rate-limit bucket. Before switching:

1. In `web/nginx/default.conf.template`, add the proxy's published ranges
   with `set_real_ip_from` (Cloudflare: https://www.cloudflare.com/ips/) and
   keep `real_ip_header X-Forwarded-For` with `real_ip_recursive on`, or use
   `real_ip_header CF-Connecting-IP` trusted only from those ranges.
2. Restrict the VPS firewall to accept 80/443 only from the proxy, or the
   limits can be bypassed by going to the server directly.
3. Keep `TRUST_PROXY_HEADERS=true` on the API (it reads the `X-Real-IP` the
   web nginx sets).

## What the owner can configure

- API limits: the environment variables in `backend/.env.example` (section
  "Settings" of `docs/specs/rate-limits.md`), set in the CapRover app's
  environment; a restart applies them. Raise `PUBLIC_*` or `SURVEY_PUBLIC_*`
  if legitimate traffic gets `503 rate_limited`; lower them under attack.
- Edge limits: the `limit_req_zone` rates and `burst` values in
  `web/nginx/default.conf.template` (a web deploy applies them). Check a
  change with `scripts/nginx-check.sh`.
- A school behind one address (NAT): the per-IP limits count the whole
  school as one client. The sign-in limit (`LOGIN_RATE_PER_MIN`, 10 per
  minute) is the one a class signing in together meets first.

## Signs of a flood

- nginx logs `limiting requests` / `limiting connections` warnings
  (`docker service logs srv-captain--kourassa-web`).
- API answers `503 rate_limited` on public routes; signed-in pages keep
  working.
- If the server itself is saturated (CPU, bandwidth), only the front proxy
  helps: turn on the proxy's attack mode.
