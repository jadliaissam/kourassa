# Realtime: the WebSocket hub (M0-T17) and stored events (M0-T18)

Code: `backend/internal/realtime` (hub.go, conn.go, events.go), migrations `00010_ws_dedupe.sql` and `00011_events.sql`, route in `internal/server`, wiring in `cmd/kourassa`. ROADMAP 2.5 is the design; the browser client is in [`socket-client.md`](socket-client.md) (M0-T19).

## Connection
- `GET /app/ws?v=1`, registered as `authz.Self` in the route registry: the session cookie is resolved before the upgrade (401 without one). A refreshed cookie rides on the 101 response.
- `v` other than `1`: 400 `bad_version`. A cross-site `Origin`: 403 `bad_origin` (`authz.CheckOrigin`, the mutating-route check; the library also requires Origin to match the host). Requests without Origin (non-browser) pass, as on REST.
- The server's 30 s read/write deadlines are cleared on the connection before it is hijacked.
- Heartbeat: a ping every 25 s (under CapRover's 60 s proxy timeout; the web nginx gives `/app/ws` 1 h timeouts), closed if the pong takes over 15 s.
- The session is re-checked before every client message and, on an idle socket, at a heartbeat at least a minute after the last check (`auth.Peek`: no sliding expiry, so an idle open tab does not keep its session alive; only REST requests and the upgrade, which can reissue the cookie, extend it). Re-checks of one connection run one at a time. An ended session (logout, revocation, deactivation, expiry) closes the socket with **4401**. A changed actor (org switch, membership lost) recomputes the topics.
- Shutdown: after `http.Server.Shutdown` (which ignores hijacked connections), `Hub.Shutdown(ctx)` closes every socket with 1001 (going away), turns away sockets upgraded meanwhile, and waits for them within the server's shutdown deadline; clients reconnect.

## Envelope
Server → client: `{v, type, topic?, seq?, id?, ts, ok?, data?, error?}`.
- `subscribed` `{topics: [...]}`: first message, and again whenever the topics change.
- Published messages carry `topic` and `type`.
- `ack` answers a client message: `{type:"ack", id, ok, data?, error?:{code, message}}`; error codes are the REST ones (`forbidden`, `read_only_impersonation`, …) plus `bad_message`, `unknown_type`, `rate_limited`, `in_progress`, `timeout`, `internal`.

Client → server: a JSON text frame `{id, type, data}`; `id` is 1–64 characters and random per message (it keys the dedupe per account, without the type). An invalid id is never echoed back.

## Topics
Server-driven only: `Topics(ctx, actor)` computes them at connect, on `Hub.Resubscribe(ctx, accountID)` (callers: membership changes and org switch, from M1-T03) and when a revalidation finds the actor changed. A client cannot ask for a topic (`subscribe` is an unknown type). M0 subscribes each account to `user:{id}`; `class:{id}` and the ephemeral `session:` / `attempt:` / `assessment:` channels come with their features.

`Hub.Publish(topic, type, data)` sends an ephemeral message (never stored) and returns the number of connections it was queued for.

**Attached channels (M1-T12):** a client message handler may call `realtime.Attach(ctx, slot, topic)` to subscribe its own connection to an ephemeral topic after authorizing it (the projector's `session:{id}:projector`). Clients still never name topics; the handler grants one. A slot holds one topic (attaching another replaces it; `realtime.Detach(ctx, slot)` empties it); channels survive topic recomputations, are dropped when the actor's org changes (a grant made in an org the connection has meanwhile left is not attached) and end with the socket; they are not listed in `subscribed`, so a client asks again after a reconnect. A stored topic cannot be attached.

## Stored events (M0-T18)
Only `user:{id}` and `class:{id}` topics keep events; everything else is ephemeral (`Publish`).
- **Emit:** `realtime.Emit(ctx, tx, topic, type, payload)` inside the service transaction that makes the change. It allocates the topic's next `seq` in `topic_seq` (an upsert: the row lock serialises the topic, so its commits happen in seq order and readers see no gap) and inserts the `events` row. A rollback drops both. Payloads hold IDs and kinds only; the client refetches over REST. A non-stored topic is an error. The row lock lasts until the commit: emit last in the transaction and, across several topics, in sorted topic order (two transactions taking the same topics in opposite orders deadlock). `created_at` is `clock_timestamp()`, taken after the lock, so per topic it grows with seq.
- **One NOTIFY per transaction:** each Emit adds its topic once to the transaction-local setting `app.event_topics`. A deferred constraint trigger on `events` calls `pg_notify('events', <that list>)` at commit for every row; the payloads are identical, so Postgres delivers one notification per transaction. Over 7900 bytes the payload is `*` (every topic).
- **Listener:** `Hub.Listen` holds one dedicated connection (`LISTEN events`, the request pool's user; reconnects with backoff from 100 ms to 10 s). Per notification, each named topic with subscribers is loaded once (500 per page, read-only transaction), from the lowest seq among its subscribers, and handed to each connection, which keeps the events past its own seq. The listener never waits for a socket or a connection's database read. After every (re)connect it catches up all subscribed topics, so events committed during a LISTEN outage are delivered, not lost. A failed load makes each subscriber read the topic itself.
- **Per-connection pump:** a goroutine per connection sends its stored events, resyncs and resume acks at the socket's pace (a separate unbuffered channel to the writer, so they never fill the 64-slot queue of ephemeral messages). A connection that would hold more than 256 events of a topic (a burst), whose seq is behind the listener's page, or that got a notification while starting, reads the topic from the database itself, page by page, with retries (100 ms to 10 s) on errors. A burst of any size is therefore delivered in order, never closed with 4000.
- **Connection seqs:** a connection is listed as a subscriber first, then reads each new stored topic's current seq; a notification arriving before the seq is known makes it read the topic from that seq, so a concurrent event is delivered rather than skipped. If the seq cannot be read the socket is closed (1011 at connect, 4000 on a resubscribe). A hole (events pruned while it lagged), seen live or in a replay, sends `resync` at the seq before the hole and continues after it.
- **Resume:** the client sends `{id, type:"resume", data:{topics:{topic: last_seq}}}`. The server acks `{resync, ignored}` (sorted) first, then, for each topic the connection is subscribed to, sends the events after `last_seq` in order, followed by live events without a gap. **Client rule (M0-T19):** until the resume ack, ignore stored events of the topics being resumed (a live event can arrive before the replay; it is sent again in order after the ack); after it, ignore events with a seq at or below the last one applied. Topics the connection does not hold are ignored (a client cannot widen its topics). When `last_seq` is beyond the replay window (older than the oldest stored event) or ahead of the server (after a restore), it sends `{type:"resync", topic, seq}` instead: the client refetches that topic over REST and continues from `seq`. Events: `{v, type, topic, seq, id, ts, data}`.
- **Prune:** the sweeper task `events.prune` (hourly) deletes events older than 7 days; `topic_seq` keeps the counter.

## Client messages
`Hub.Register(type, Handler{Access, Write, ImpersonationWrite, Dedupe, Run})`. Per message, in order (messages of one connection run one at a time):
0. Once the server has started closing the socket, arriving frames are not run.
1. Rate limit: token bucket per connection, 10/s sustained, burst 20 → `rate_limited` (junk frames count too).
2. Not a JSON text frame with an id and a type → `bad_message`; unknown type → `unknown_type`.
3. Session re-resolved (above); `authz.Guard(actor, Access, Write, ImpersonationWrite)` — the REST guard, so impersonation writes are refused the same way; the handler runs `authz.Authorize` on the rows it loads.
4. `Run` with a 5 s timeout.
5. `Dedupe`: the message claims `ws_dedupe(account_id, msg_id)` before running, and its ack is stored there (`json`, replayed byte for byte, original `ts` included). A retried id, also after a reconnect and also while the first copy still runs, never runs again: it gets the stored ack, or `in_progress` until the first copy finishes. Only final outcomes are stored (success or a 4xx-style error); a timeout or an internal error frees the claim, so a retry runs. Acks hold IDs and codes only, like event payloads. The sweeper task `ws.dedupe_prune` (hourly) deletes acks older than 24 h. Writes with a natural idempotency key (check-in, autosave) skip it.

## Back-pressure
Each connection has a bounded send queue (64 messages) for ephemeral messages and acks; stored events go through the pump (above). A publish that finds the queue full closes the socket with **4000 (resync required)**: the client reconnects and refetches over REST. Client messages are limited to 64 KiB (the socket is closed with 1009 above). There is no per-account connection cap yet (each socket: 4 goroutines, a 64-slot queue, a session check a minute); add one if abuse shows up. `Resubscribe` scans all connections; an account index can come with M1's membership events.

## Metric
`Hub.Connections()` is the number of open sockets (the admin home shows it, M0-T23).

## Tests
`internal/realtime/events_test.go`: one notification per transaction (each topic once; none after a rollback), live delivery in order and only to subscribers, resume (ack first, replay, ignored topics, no repeats afterwards), resume gap or ahead → resync, no lost events across a listener restart, a hole in live delivery → resync, bursts larger than the send queue (700 live in one transaction, 600 replayed) in order without a close, concurrent emitters on one topic delivered in seq order, the `*` notification, prune. `internal/realtime/hub_test.go`: upgrade rules, topic authorization, per-message re-authorization (student, impersonation refused and allow-listed, ended session → 4401), idempotent ack across reconnects and accounts plus the TTL prune, a concurrent duplicate running once, a non-final outcome retried, rate limit, slow consumer (4000, others unaffected), resubscribe and idle revalidation without sliding the session, 1009, the server deadlines cleared (fixture server with 300 ms deadlines), shutdown (1001, waits, late sockets turned away). `scripts/smoke.sh` checks the upgrade through the proxy (401 without a session, 101 with one).
