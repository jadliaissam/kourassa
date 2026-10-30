# Realtime: the WebSocket hub (M0-T17)

Code: `backend/internal/realtime` (hub.go, conn.go), migration `00010_ws_dedupe.sql`, route in `internal/server`, wiring in `cmd/kourassa`. ROADMAP 2.5 is the design; stored events (`events`, `topic_seq`, resume) come in M0-T18 and the browser client in M0-T19.

## Connection
- `GET /app/ws?v=1`, registered as `authz.Self` in the route registry: the session cookie is resolved before the upgrade (401 without one). A refreshed cookie rides on the 101 response.
- `v` other than `1`: 400 `bad_version`. A cross-site `Origin`: 403 `bad_origin` (`authz.CheckOrigin`, the mutating-route check; the library also requires Origin to match the host). Requests without Origin (non-browser) pass, as on REST.
- The server's 30 s read/write deadlines are cleared on the connection before it is hijacked.
- Heartbeat: a ping every 25 s (under CapRover's 60 s proxy timeout; the web nginx gives `/app/ws` 1 h timeouts), closed if the pong takes over 15 s.
- The session is re-resolved before every client message and, on an idle socket, at a heartbeat at least a minute after the last check. An ended session (logout, revocation, deactivation, expiry) closes the socket with **4401**. A changed actor (org switch, membership lost) recomputes the topics.
- Shutdown closes every socket with 1001 (going away) via `http.Server.RegisterOnShutdown`; clients reconnect.

## Envelope
Server → client: `{v, type, topic?, seq?, id?, ts, ok?, data?, error?}`.
- `subscribed` `{topics: [...]}`: first message, and again whenever the topics change.
- Published messages carry `topic` and `type`.
- `ack` answers a client message: `{type:"ack", id, ok, data?, error?:{code, message}}`; error codes are the REST ones (`forbidden`, `read_only_impersonation`, …) plus `bad_message`, `unknown_type`, `rate_limited`, `timeout`, `internal`.

Client → server: `{id, type, data}`; `id` is 1–64 characters, unique per account (it keys the dedupe).

## Topics
Server-driven only: `Topics(ctx, actor)` computes them at connect, on `Hub.Resubscribe(ctx, accountID)` (callers: membership changes and org switch, from M1-T03) and when a revalidation finds the actor changed. A client cannot ask for a topic (`subscribe` is an unknown type). M0 subscribes each account to `user:{id}`; `class:{id}` and the ephemeral `session:` / `attempt:` / `assessment:` channels come with their features.

`Hub.Publish(topic, type, data)` sends an ephemeral message (never stored) and returns the number of connections it was queued for.

## Client messages
`Hub.Register(type, Handler{Access, Write, ImpersonationWrite, Dedupe, Run})`. Per message, in order (messages of one connection run one at a time):
1. Rate limit: token bucket per connection, 10/s sustained, burst 20 → `rate_limited`.
2. Unknown type → `unknown_type`.
3. Session re-resolved (above); `authz.Guard(actor, Access, Write, ImpersonationWrite)` — the REST guard, so impersonation writes are refused the same way; the handler runs `authz.Authorize` on the rows it loads.
4. `Run` with a 5 s timeout.
5. `Dedupe`: the ack is stored in `ws_dedupe(account_id, msg_id, result)`; a retried id (also after a reconnect) gets the stored ack without running again. Only final outcomes are stored (success or a 4xx-style error), not timeouts or internal errors. The sweeper task `ws.dedupe_prune` (hourly) deletes acks older than 24 h. Writes with a natural idempotency key (check-in, autosave) skip it.

## Back-pressure
Each connection has a bounded send queue (64 messages). A publish that finds it full closes the socket with **4000 (resync required)**: the client reconnects and refetches over REST. Client messages are limited to 64 KiB (1009 above).

## Metric
`Hub.Connections()` is the number of open sockets (the admin home shows it, M0-T23).

## Tests
`internal/realtime/hub_test.go`: upgrade rules, topic authorization, per-message re-authorization (student, impersonation, ended session → 4401), idempotent ack across reconnects and accounts plus the TTL prune, rate limit, slow consumer (4000, others unaffected), resubscribe and idle revalidation, shutdown. `scripts/smoke.sh` checks the upgrade through the proxy (401 without a session, 101 with one).
