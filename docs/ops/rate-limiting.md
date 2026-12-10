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

## Before a deploy: are the client IPs real?

Every per-IP limit depends on nginx seeing the real client address. Check it
once after any change to CapRover, the proxy chain or the nginx template:

1. From a known address (a phone on mobile data), open the site.
2. Read the web container's access log
   (`docker service logs --tail 50 srv-captain--kourassa-web`): the first
   field of your request's line must be that address. A `10.x`, `172.x` or
   `192.168.x` address there means `set_real_ip_from` does not cover the hop
   in front and every visitor shares one bucket: fix it before relying on
   the limits.
3. Sign in once and open the account's devices page: the session's IP must
   be the same address (the API reads `X-Real-IP` with
   `TRUST_PROXY_HEADERS=true`).

## If a proxy such as Cloudflare is put in front

**Status (2026-12-10): production IS behind Cloudflare** (`Server: cloudflare` in the responses), and its published IPv4/IPv6 ranges are already trusted in `web/nginx/default.conf.template` (`set_real_ip_from`), so the edge and API limits key on the visitor, not on the Cloudflare address. Refresh that list from https://www.cloudflare.com/ips/ when Cloudflare changes it.


The web nginx would then see the proxy's addresses as the client, and every
visitor would share one rate-limit bucket. Before switching:

1. Cloudflare dashboard: add the domain, point the DNS records at the VPS
   with the proxy (orange cloud) on, SSL mode "Full (strict)" (CapRover
   keeps its certificate).
2. In `web/nginx/default.conf.template`, add every published Cloudflare
   range (https://www.cloudflare.com/ips/, IPv4 and IPv6) with
   `set_real_ip_from`, next to the private ranges, and keep
   `real_ip_header X-Forwarded-For` with `real_ip_recursive on` (CapRover's
   nginx appends Cloudflare's address after the client's). Never trust
   `CF-Connecting-IP` or `X-Forwarded-For` from any other source.
3. Restrict the VPS firewall to accept 80/443 only from those ranges, or the
   limits (and Cloudflare) can be bypassed by going to the server directly.
4. Keep `TRUST_PROXY_HEADERS=true` on the API.
5. Redo the client IP check above.
6. Optional: a Cloudflare rate limiting rule on `/app/auth/login` and
   `/public/`, and "Under Attack" mode during an attack.

## What the owner can configure

- API limits: the environment variables in `backend/.env.example` (section
  "Settings" of `docs/specs/rate-limits.md`), set in the CapRover app's
  environment; a restart applies them. Raise `PUBLIC_*` or `SURVEY_PUBLIC_*`
  if legitimate traffic gets `503 rate_limited`; lower them under attack.
- Edge limits: the `limit_req_zone` rates and `burst` values in
  `web/nginx/default.conf.template` (a web deploy applies them). Check a
  change with `scripts/nginx-check.sh`.
- A school behind one address (NAT): the per-IP limits count the whole
  school as one client. Sign-in counts failures only (`LOGIN_RATE_PER_MIN`,
  30 per minute), sign-up 10 per minute (`SIGNUP_RATE_PER_MIN`), and the
  QR check-in has a loose edge zone and no API gate.

## Signs of a flood

- nginx logs `limiting requests` / `limiting connections` warnings
  (`docker service logs srv-captain--kourassa-web`).
- API answers `503 rate_limited` on public routes; signed-in pages keep
  working.
- If the server itself is saturated (CPU, bandwidth), only the front proxy
  helps: turn on the proxy's attack mode.
