# Class chat (M8)

Plan: `docs/plans/M8.md` (decisions 1–6, 12; task M8-T01). Code: `backend/internal/chat` (`chat.go`: the settings, the channel list, the messages, the delete; `send.go`: the one send function behind REST and the socket), migration `00091_chat.sql`, queries `internal/db/queries/chat.sql`. Realtime: `docs/specs/realtime.md`.

M8-T01a is the server (this page); T01b the screens; T02 the DMs, T03 the attachments, T04 moderation, T05 unread counts, typing and presence, T06 data rights.

## Decided (M8-T01a, by the implementer; the controller may overturn)
- **The class channel is made when the owner first turns the switch on** (`INSERT … ON CONFLICT DO NOTHING`, unique per class), never by a read. Before that the class has no channel and every list is empty.
- **Off is `403 chat_disabled` for a student on the channel's routes** (read, send, delete); the class's list (`GET /app/classes/{id}/chat`) is an empty `channels` instead, because it is a list of what the caller can see (T02's DM can be on while the class channel is off).
- **Off refuses the owner's sends too** (`403 chat_disabled`): nobody would read them. The owner keeps reading the history.
- **A resend is answered before the send limit, the switch and the read-only checks**: a message stored just before the switch went off (or the class was archived) is still acknowledged with the stored message, and a resend is never refused `429`. A resend returns the stored message whatever body it carries (`client_id` is the key). The same `client_id` in another channel is `409 client_id_reused` and returns nothing of the stored message.
- **Body:** CRLF and CR become LF, then the ends are trimmed (Unicode white space); 1–2,000 characters remain; valid UTF-8; no control character but newline and tab (C0, DEL and C1 refused); no bidi embedding, override or isolate (U+202A–U+202E, U+2066–U+2069: they can make a message read other than it is written). The marks LRM/RLM and ZWJ/ZWNJ stay: Arabic text and emoji need them.
- **`client_id`:** 1–64 of `A–Z a–z 0–9 - _` (the browser's `crypto.randomUUID()`).
- **Ids grow in commit order per channel.** A send locks its channel row and takes a UUIDv7 above the channel's `last_message_id` (that id plus one in its random bits when the clock gives one at or below it), so a reader's `?after=` never skips a message committed late. Every insert into `chat_messages` must take that lock and advance `last_message_id` (said in `queries/chat.sql`).
- **Writes check under locks.** A send or a delete first shares the class row (`ShareChatClass`, `FOR SHARE`), then locks the channel row (`ChatWriteTarget`, `FOR NO KEY UPDATE`, with the access check, the switch, the read-only facts and the writer's name), then (a delete) the message. The switch, a class archive, a member's removal and a join decision all lock the class row first (`FOR NO KEY UPDATE`), so they wait for a write in flight or the write sees them. Lock order is always class → channel → message: the class purge (class `FOR UPDATE`, then the cascades to channels and messages) and the switch (class, then the channel's insert, which takes no row lock) follow it, so no cycle. The member row is not locked: every status change locks the class first, and a member lock would make a cycle with the student's deletion (account `FOR UPDATE` → member update, against send's member lock → the sender's account key share). Not covered: an org archived or an owner deactivated by the platform admin during a send (they lock neither row); the send commits as if it came first.
- **The send limit is in process** (`auth.Limiter`, keyed by account, sliding 10 s): the API runs as one instance. Several instances would each allow the rate. Validation errors, a channel without access and a resend do not count (checked first); every other attempt counts, the read-only and switch refusals too.
- **Own delete only** (T04 adds the owner's moderation): another's message is `403 not_author`, also for the owner. Deleting an already deleted message is `204` with no new event. Not audited (T04 audits the owner's deletion of another's).
- **The professor's class read** (`GET /app/classes/{id}`, every class view) carries `chat_class_enabled`; only `PUT …/chat-settings` changes it.
- **A deleted student's messages stay as tombstones** ("compte supprimé", decision 11): `sender_id` becomes `NULL`, the message reads `sender: null`, `deleted.by: "account"`.
- **A switch change is told** on the class topic (`chat.settings {class}`), so an open student page shows or hides the channel.

## Data (org RLS, the class's org)
- `classes.chat_class_enabled boolean NOT NULL DEFAULT false` (`UPDATE` granted on that column).
- `chat_channels(id, org_id, class_id, kind 'class'|'dm', member_id NULL, last_message_id NULL, created_at)`: `kind = 'class'` exactly when `member_id` is null; unique `(class_id) WHERE kind = 'class'` and `(member_id) WHERE kind = 'dm'` (the DM part is reserved for T02); `(class_id, org_id) → classes` and `(member_id, class_id, org_id) → class_members`, both `ON DELETE CASCADE`. Grants: `SELECT`, `INSERT (id, org_id, class_id, kind, member_id)`, `UPDATE (last_message_id)`.
- `chat_messages(id uuid v7, org_id, class_id, channel_id, sender_id NULL → accounts ON DELETE SET NULL, client_id, body, file_id NULL, created_at, deleted_at NULL, deleted_by NULL → accounts ON DELETE SET NULL)`: unique `(sender_id, client_id)`; `client_id` 1–64 characters, `body` ≤ 2,000; a live message has a body (or, from T03, a file), a tombstone neither; a message without a sender is a tombstone; `(channel_id, class_id, org_id) → chat_channels ON DELETE CASCADE` (the class is the channel's). Indexes: `(channel_id, id)` (pages), `(deleted_by)` partial. `file_id` is reserved (T03 adds its foreign key and grant). Grants: `SELECT`, `INSERT (id, org_id, class_id, channel_id, sender_id, client_id, body)`, `UPDATE (body, deleted_at, deleted_by)`; no `DELETE`.
- `app_purge_student` is redefined (00078's body plus the chat step), and `purge_student` policies let it reach both tables.
- Additive (a column with a default, two tables, a new version of a function).

## API
`Cache-Control: no-store` on every answer. Dates are instants (RFC 3339). Access: the class's owner in the active org, or an active student member of the class; anyone else (another org, a colleague, a student of another class, a pending, rejected or removed member, an unknown id) `404`; the platform admin `403 forbidden` (no academic content); an impersonation reads, its writes are `403 read_only_impersonation`. A read-only class (archived class or org, inactive owner) is read; its writes are `409 class_read_only`.

| Route | Access | |
|---|---|---|
| `PUT /app/classes/{id}/chat-settings` `{class_enabled}` | Professor (owner) | `{chat}` as below. `class_enabled` is required (`400 invalid_settings`). On makes the class channel the first time. A change is audited `class.chat_settings_changed` `{class_enabled}` and told `chat.settings`; no change writes nothing. |
| `GET /app/classes/{id}/chat` | Academic | `{chat: {class_enabled, read_only, channels: [{id, kind, enabled, can_send}]}}`. `read_only` is `""` or `class_archived` / `org_archived` / `owner_inactive`. The owner gets the class channel on or off (once it exists); a student only while on. `can_send`: on, not read-only, not an impersonation. |
| `GET /app/chat/channels/{id}/messages?before=\|after=&limit=` | Academic | `{messages: [message], more}`. Keyset on the message id: `before` (or no cursor: the newest page) is **newest first**; `after` is **oldest first** (the live catch-up). `limit` 1–50, default 50 (`400 bad_limit`); a cursor is a message id (`400 bad_cursor`; both at once too). `more`: the page was cut at `limit`. |
| `POST /app/chat/channels/{id}/messages` `{client_id, body}` | Academic | `201 {message}`, or `200 {message}` for a resend. `400 invalid_client_id`, `invalid_body`; `403 chat_disabled`; `409 class_read_only`, `client_id_reused`; `429 rate_limited` with `Retry-After`. |
| `DELETE /app/chat/messages/{id}` | Academic | `204`. The sender's own message: the body goes, `deleted_at` and `deleted_by` stay, `chat.deleted` is told. `403 not_author`; the channel's rules as above (`403 chat_disabled` for a student while off, `409 class_read_only`). |

A **message**: `{id, channel_id, sender, mine, body, created_at, deleted}`; `sender` `{id, name, role}` or `null` (the sender's account was deleted); `role` `professor` or `student`; `name` the account's display name (no email, no photo); `deleted` `null` or `{at, by}` with `by` `author`, `account` (the sender's account was deleted), `professor` (T04) or `""` (the professor's account that deleted it is gone), and then `body` is `""`. Pages are index ranges: `id < before` (or below the largest uuid) and `id > after`. A removed member's messages stay, with their name.

## Socket
`chat.send {channel_id, client_id, body}` (`Hub.Register`: `authz.Academic`, `Write`, no dedupe: `client_id` is the natural key). The ack is `{message}` or the REST error code (`not_found`, `chat_disabled`, `invalid_body`, …); the send limit answers `rate_limited` with the seconds to wait as its message (the hub's own per-connection `rate_limited` has no number). An invalid `data` is `invalid_message`.

Both paths run `chat.send`'s one function: authorize (org, impersonation), validate, then one transaction: the class shared and the channel locked with the caller's access, a resend, a limit slot, read-only, the switch, the insert (`ON CONFLICT (sender_id, client_id) DO NOTHING`; a concurrent send of the same `client_id` into this channel waits for the lock and is a resend, into another channel loses the race and is `409 client_id_reused`), the channel's last id, and last the stored event. The reply is built from the access statement (the writer's name and kind) and the insert's `created_at`, with no second read. Events go to the topics of the channel's kind: `class:{id}` for a class channel; a DM's (T02) go to its participants' `user:` topics, never the class's (an error until T02).

## Events (stored, on `class:{class_id}`, ids only)
- `chat.message {channel, id}`: a new message (not on a resend). Readers fetch `?after=<their last id>`.
- `chat.deleted {channel, id}`: a tombstone; readers refetch that message's page.
- `chat.settings {class}`: the switch changed; readers refetch `GET /app/classes/{id}/chat`.

Bodies never go into the event log, so a deleted message never replays. The class topic holds the owner and the active students (`classes.Topics`); a removal emits `membership.changed` and resubscribes the member's sockets at once, so a removed member stops receiving (an event already queued to their socket before the resubscribe carries ids only, and its fetch is `404`).

## Rate limit
`CHAT_SEND_RATE` (default 20) messages per account per 10 seconds, REST and socket together.

## Data rights
- **A class purge** takes the channels (the class's cascade; a DM channel with its member's) and their messages (the channel's cascade). No change to `app_purge_class`.
- **A student's deletion** (`app_purge_student`) keeps their messages as tombstones: the text (and file) cleared, `deleted_at` set, then the account's deletion sets `sender_id` (and any `deleted_by` of theirs) to `NULL`. Their DM channels (one per membership, T02) go with their messages, the professor's included (decision 11). M8-T06 adds the export.

## Tests
`internal/chat/chat_test.go`:
- `TestChatSettings`: off by default (owner, student, the class read); `400`, colleague and other org `404`, a student `403`, impersonation `403` (no channel made); on: the channel made once, audited once, one `chat.settings`; the student sees it; impersonation reads with `can_send` false; off: the student's list empty, the owner's kept; on again: the same channel; archived `409`, `read_only` said.
- `TestChatMessages`: a send (trimmed, CRLF), a resend `200` with the stored message (one row, one event, the payload ids only), the same `client_id` in another channel `409` without leaking; body and `client_id` checks (empty, 2,001, NUL, BEL, C1, spaces); newline and tab kept; the professor's message; keyset pages both ways, `more`, bad cursors and limit; ids in commit order; own delete (tombstone, one `chat.deleted`, again `204`), another's `403 not_author` (classmate and owner), impersonation `403`; a resend of a deleted message returns the tombstone; impersonation reads; off: students `403 chat_disabled` on read, send and delete, the owner reads and cannot send; on again: history back; read-only (archived class, archived org, inactive owner): reads, `409` on writes.
- `TestChatAccess`: the IDOR suite (`authztest.RunIDOR`) as another org's professor, a colleague, another class's student, a pending, a rejected and a removed member, a student of the org outside the class, on all five routes, nothing leaked; the admin `403`; a member removed after writing `404` at once, their message kept with their name; `authztest.CheckRegistry` on the routes.
- `TestChatRateLimit`: 20 sends pass (resends do not count), the 21st `429` with `Retry-After`, a resend at the limit still `200`; a classmate still sends.
- `TestChatSendRollsBack`: a send whose transaction rolls back leaves no message and no event.
- `TestBody`: the normalization (CR, trim, RLM, LRM, ZWNJ, ZWJ emoji) and refusals (controls, invalid UTF-8, bidi embeddings, overrides, isolates).

`internal/chat/concurrency_test.go`: ten parallel sends of one `client_id` (one row, one event, one `201`, the same id in every reply); one `client_id` into two channels at once (one `201`, one `409`, five rounds); three writers in parallel while a reader follows `?after=` (it sees every message, in order); a DM channel `404` on read, send and delete with no class event; a deleted account's message (`sender: null`, `by: "account"`; a live message without a sender refused by the table); `nextID` (a last id in the future, the carry from `0xff` low bytes keeping the version and variant).

`internal/chat/socket_test.go` (`TestChatSocket`, the acceptance): a socket send reaches the owner's and the active students' sockets as `chat.message` on the class topic and not another class's student; a resend (socket and REST) stores one message and one event; refusals are acked with their code (`invalid_body`, `not_found`, `chat_disabled`, `class_read_only`); a removed member's socket loses the class topic at once, gets no further message and `404`; the limit counts REST and socket together (the 21st `rate_limited` on both); impersonation's send refused.

Elsewhere: `internal/db/rls_test.go` (cross-tenant cases for both tables), `internal/attendance/purge_test.go` (a class and a DM channel with messages purged), `internal/attendance/deletion_test.go` (her messages stay as tombstones without a sender and without their text, others' stay, her DM channel goes with its messages), `internal/server/server_test.go` (the access classes), `internal/server/impersonation_test.go` (every registered write message type, `chat.send` among them, refused by the guard; the live refusal is in `socket_test.go`).

## Open
- **Late joiners read the whole history** of the class channel (it is the class's room).
- **A disabled student account** keeps its messages and name; its sessions end, so it reads nothing.
- **One instance:** the send limit and the hub assume one API instance (ROADMAP 2.5).
