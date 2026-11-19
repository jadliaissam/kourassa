# Chat fan-out to 300 sockets (M8-T06b)

The M8 plan's load check (M8-T06, `docs/plans/M8.md`): 300 students and their professor hold a socket each on one class whose channel is on; one message is sent and fanned out to all of them. The figure asked for is the time from the send to the last delivery. The send path serialises each class on its topic (`chat.send` locks the class and the channel, then emits `chat.message` last in the transaction: accepted risk in M8-T01a, "T06 measures it").

## How it runs
`make loadtest-chat [ARGS="-n 300 -rounds 10"] [OUT=docs/perf/<name>.json]` (`scripts/loadtest/chat.sh` + the Go tool `scripts/loadtest/chat`), like the check-in test (`docs/perf/checkin.md`):
- A fresh `kourassa_load_chat` database on the dev Postgres, and the API built from the checkout with production defaults (`DB_MAX_CONNS` 10, the send limit `CHAT_SEND_RATE` 20 per 10 s, the socket's per-connection limit) and `GOMAXPROCS=${LOADTEST_PROCS:-2}` (the VPS's vCPUs), on port 8094 (the dev server on 8080 is left alone).
- Setup writes a throwaway org straight into the database: a professor, 300 students, their memberships and signed-in sessions (the token sent under both cookie names, M8-T09). The course and class go through the API as the professor, who turns the class channel on (`PUT /app/classes/{id}/chat-settings`).
- 301 sockets connect over 5 s (the 300 students and the professor), each waiting for `subscribed`. Each then reads the channel's first page, as the web does when the channel opens.
- 10 messages, one at a time, 2 s apart after the last delivery, alternately by the professor and by a student, over the socket (`chat.send`, as the web sends).
- Every socket, on its `chat.message {channel, id}` event, fetches `GET /app/chat/channels/{id}/messages?after=<its last id>` (one fetch in flight per socket, as the web's open channel does). This is the worst case: in the web only a reader whose channel is open fetches; the others only bump their unread count.
- Measured per message: the send's ack, the time from the send to the **last socket's event** (the delivery) and to the **last socket's fetch** holding the message (the message on every screen); over all sockets and messages the same two distributions; the API's RSS (`ps`, every 100 ms) and the database's active backends (`pg_stat_activity`, every 100 ms).
- Pass: no error, every socket got every event (3,010) and every fetch held its message (3,010).

## Results (2026-11-19, branch `m8-t06b-release` on `f6c6473`: all of M8 merged locally)
Machine: Apple M3 (8 cores, 16 GB), Postgres 17 in Docker, the API as a native binary; client and server on the same machine (no network latency, no TLS, no nginx). Ten messages per run.

| Run | API CPUs | Errors · events · fetches | Ack p50 / max (ms) | **Send → last socket's event** p50 / max (ms) | Send → last socket's fetch p50 / max (ms) | All sockets: event p50 / p95 (ms) | All sockets: fetch p50 / p95 (ms) | API RSS before → max | Active backends (max) |
|---|---|---|---|---|---|---|---|---|---|
| [`chat-fanout-2026-11-19.json`](chat-fanout-2026-11-19.json) | 2 | 0 · 3010/3010 · 3010/3010 | 25.2 / 32.9 | **39.0 / 50.1** | 226.4 / 236.4 | 35.5 / 47.6 | 180.8 / 224.2 | 91 → 194 MB | 3 |
| [`chat-fanout-2026-11-19-1cpu.json`](chat-fanout-2026-11-19-1cpu.json) | 1 | 0 · 3010/3010 · 3010/3010 | 27.8 / 33.6 | **41.9 / 49.0** | 237.9 / 325.6 | 36.1 / 46.2 | 191.9 / 244.3 | 90 → 184 MB | 5 |

- **The delivery:** the last of the 301 sockets has the event 39–42 ms (p50) after the send, at most 50 ms; the first message of a run is the fastest (18–22 ms). About 25 ms of it is the send itself (the ack: the transaction with the class and channel locks, the insert, the stored event, the commit); the listener then reads the topic once and hands the event to the 301 pumps in about 15 ms. No event was lost and none came late.
- **On every screen:** with all 301 sockets fetching the new message at once, the last fetch holds it 226–238 ms (p50) after the send, at most 326 ms (the first message of the one-CPU run). The fetches queue on the pool of 10 database connections and the API's 1–2 CPUs (each is a session check and one indexed keyset read); the median socket has it in about 180–190 ms.
- **Memory:** 90 → 184–194 MB RSS at peak with 301 sockets and 301 simultaneous fetches, under the 256 MB budget proposed in `docs/perf/checkin.md`, but about twice the check-in test's peak (~100 MB): the 301 HTTP requests at once (the check-in had 30 REST students) add their buffers and connections to the sockets' ~50 KB each. Watch it on the VPS.
- **Database:** at most 3–5 active backends (the pool of 10 never saturated the database; the fetches wait in the API for a connection).

**Verdict:** no fix needed. One message reaches all 300 students' sockets in about 40 ms and is on every open screen within a quarter of a second, far under the one-second bound used for the other fan-outs (`docs/perf/announcement-fanout.md`). The per-class serialisation of the send (accepted risk in M8-T01a) costs one transaction of about 25 ms per message; a class would need about 40 messages a second to queue, and the send limit (20 per 10 s per account) and the socket's 10/s per connection bound what one account can do.

## What this does not cover
- **The real server** (2 GB VPS, accepted risk 9), nginx and TLS in front, and phones on campus Wi-Fi: the fetches would spread over the clients' latency instead of arriving in the same millisecond, which helps the server. A run there needs 300 throwaway accounts in production (owner decision); the tool takes `-base` and `-db`, so it can run against a staging app on the same server.
- **A busy class:** messages one at a time here; several senders at once queue on the class's lock (each send is one short transaction). Bursts of typing frames are ephemeral (`Publish`, one per 3 s per channel per connection) and not measured.
- **Attachments:** a photo adds one presigned `GET` per reader that shows it (from the bucket, not the API).
- **DMs:** a DM's events go to two `user:` topics only; no fan-out.
