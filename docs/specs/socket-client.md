# Socket client (M0-T19)

Code: `web/src/realtime/` (socket.ts, registry.ts, optimistic.ts, RealtimeProvider.tsx, socket-context.ts); wiring in `router.tsx` (`createApp`) and `App.tsx`. The server side and the protocol are in [`realtime.md`](realtime.md).

## Lifecycle
- One `SocketClient` per app (`app.socket`), on `GET /app/ws?v=1` (same origin, `ws:` or `wss:` from the page). The Vite dev and preview proxy forwards it (`ws: true`); nginx does in production.
- `RealtimeProvider` (in `App`, inside the QueryClientProvider) starts it while the `['me']` cache entry holds an account and stops it when that changes: sign-out, a 401 anywhere, a login as someone else. It reads the cache directly, not through `useQuery`: an observer keeps the old account after `forgetSession` clears the cache.
- Status (`useSocketState()`): `idle` (anonymous or stopped), `connecting` (first attempt since start), `online` (the server's first `subscribed` arrived), `offline` (dropped or never opened, a retry is scheduled), `ended` (4401). `pending` counts the client messages without an ack.
- `stop()` closes with 1000, fails pending messages with `stopped` and forgets the seqs.

## Reconnect
- Every close except 4401 retries: 1001 (deploy), 1006 (network), 1011, 4000 (resync required). Delay for attempt *n*: `min(30 s, 500 ms × 2ⁿ)`, times a random factor in [0.5, 1]. The first `subscribed` of a connection resets *n*, so a drop of a working connection comes back within 250–500 ms.
- The browser's `online` event retries at once.
- A handshake that never opened may be a refused upgrade (401 has no visible close code): the client asks `GET /app/me`, and a 401 ends the session as below. A network error keeps retrying.
- **4401** (session ended): no retry; pending messages fail with `session_ended`; `createApp`'s `endSession` clears the cache and goes to `/login?returnTo=…&expired=true`, as a REST 401 does.

## Resume and seqs
- The client keeps the last applied seq per stored topic (`user:`, `class:`) across reconnects, in memory only (a reload starts over from REST).
- On each new connection's first `subscribed`: topics with a known seq are resumed (`{id, type:"resume", data:{topics:{t: seq}}}`). After a drop (not on the first connection since start), everything else (ephemeral topics, stored topics with no event seen yet) is refetched over REST. Seqs of topics no longer subscribed are dropped.
- Until the resume ack, stored events **and resyncs** of the resumed topics are ignored; afterwards, a stored event with a seq at or below the last applied one is ignored. Topics in the ack's `ignored` lose their seq. Topics in its `resync` get a `resync` message next, handled as below. A failed resume ack (rate limit, server error) refetches its topics and forgets their seqs: the connection then follows them from the server's current seq.
- `resync {topic, seq}`: refetch the topic, continue after `seq`.
- A later `subscribed` on the same connection (topics recomputed): new topics are refetched (they start at the server's current seq).
- Ephemeral events (no seq) are applied as they come.

## Cache registry (`registry.ts`)
- `events.on(type, (event, queryClient) => …)`: how an event patches the cache. Payloads hold IDs and kinds only, so a patch usually invalidates the queries the event touches. One handler per type; an unregistered type is ignored (its seq still counts).
- `events.onRefetch(prefix, (topics, queryClient) => …)`: how topics (`class:`, `session:`…) are refetched. Topics no handler claims fall back to `queryClient.invalidateQueries()` (every active query), called once per batch.
- Features register at module import time; M0 registers nothing (no event types yet).

## Client messages and optimistic writes
- `socket.send(type, data, {id?, timeoutMs?})` resolves with the ack's `data` or rejects with `SocketError {code}` (the ack's code, or `timeout`, `stopped`, `session_ended`, `not_started`). The id is random unless given (to retry a known message).
- While offline or before `subscribed`, messages wait; on every new connection all unacked messages are sent again with the same id (the server's dedupe runs each once). `in_progress` (the first copy still runs) is asked again after 1 s.
- The timeout defaults to 30 s and counts from the call, offline time included; `Infinity` waits until stopped. A timed-out message may still have run.
- `sendOptimistic(socket, queryClient, {queryKey, update, type, data})`: cancels fetches of the key, applies `update` to the cache, sends; on failure puts the previous value back and invalidates the key. `useSocketState().pending` drives a "not saved yet" hint.

## Offline banner
- "Hors ligne — reconnexion…" / "غير متصل — جارٍ إعادة الاتصال…" (`realtime.offline`): a thin pill at the top centre (`offline-banner`, `role="status"`), shown once the socket has been `offline` for 1 s, so a deploy's quick reconnect does not flash it. Hidden when online, and never for anonymous visitors.

## Not done yet
- No client-side heartbeat: a half-open connection is noticed only when the server's ping times out and it closes the socket, or when the browser reports the network down.
- Seqs and pending messages are not persisted; M3-T08 adds the `sessionStorage` queue for autosave.

## Tests
- `realtime/socket.test.ts` (mock socket, `test/mockSocket.ts`, fake timers): URL and status, dedupe by seq, backoff growth, cap and reset, resume (live event before the ack ignored, replay in order), resync (live and after a resume), `ignored` and failed resume acks, topics changed on an open connection, 4401, 4000, a failed handshake with a lost session, the `online` event, send/ack/error, resend with the same id after a drop, `in_progress`, timeout, stop, junk frames.
- `realtime/registry.test.ts`, `realtime/optimistic.test.ts`.
- `realtime/RealtimeProvider.test.tsx` (the whole app, `renderApp` injects the mock): no socket when anonymous; a drop shows the banner after the delay, the reconnect hides it and resumes from the last seq; 4401 lands on login with the expired notice; sign-out closes the socket.
- `e2e/tests/realtime.spec.ts`: Playwright routes the socket to the real server, cuts it, holds the retries off until the banner shows, then lets one through and waits for the banner to go.
