# Class chat (M8)

Plan: `docs/plans/M8.md` (decisions 1–6, 12; task M8-T01). Code: `backend/internal/chat` (`chat.go`: the settings, the channel list, the messages, the delete; `send.go`: the one send function behind REST and the socket), migration `00091_chat.sql`, queries `internal/db/queries/chat.sql`. Realtime: `docs/specs/realtime.md`.

M8-T01a is the server (this page); T01b the screens; T02 the DMs, T03 the attachments, T04 moderation, T05 unread counts, typing and presence, T06 data rights.

## Decided (M8-T01a, by the implementer; the controller may overturn)
- **The class channel is made when the owner first turns the switch on** (`INSERT … ON CONFLICT DO NOTHING`, unique per class), never by a read. Before that the class has no channel and every list is empty.
- **Off is `403 chat_disabled` for a student on the channel's routes** (read, send, delete); the class's list (`GET /app/classes/{id}/chat`) is an empty `channels` instead, because it is a list of what the caller can see (T02's DM can be on while the class channel is off).
- **Off refuses the owner's sends too** (`403 chat_disabled`): nobody would read them. The owner keeps reading the history.
- **A resend is answered before the switch and read-only checks**: a message stored just before the switch went off (or the class was archived) is still acknowledged with the stored message. A resend returns the stored message whatever body it carries (`client_id` is the key). The same `client_id` in another channel is `409 client_id_reused` and returns nothing of the stored message.
- **Body:** CRLF and CR become LF, then the ends are trimmed (Unicode white space); 1–2,000 characters remain; valid UTF-8; no control character but newline and tab (C0, DEL and C1 refused). Format characters (RLM/LRM, ZWJ, ZWNJ) stay: Arabic text and emoji need them.
- **`client_id`:** 1–64 of `A–Z a–z 0–9 - _` (the browser's `crypto.randomUUID()`).
- **Ids grow in commit order per channel.** A send locks its channel row and takes a UUIDv7 above the channel's `last_message_id` (that id plus one when the clock gives one at or below it), so a reader's `?after=` never skips a message committed late.
- **The send limit is in process** (`auth.Limiter`, keyed by account, sliding 10 s): the API runs as one instance. Several instances would each allow the rate. Validation errors do not count (checked first); a resend that finds its message gives its slot back; every other attempt counts, refused ones too.
- **Own delete only** (T04 adds the owner's moderation): another's message is `403 not_author`, also for the owner. Deleting an already deleted message is `204` with no new event. Not audited (T04 audits the owner's deletion of another's).
- **The professor's class read** (`GET /app/classes/{id}`, every class view) carries `chat_class_enabled`; only `PUT …/chat-settings` changes it.
- **A switch change is told** on the class topic (`chat.settings {class}`), so an open student page shows or hides the channel.

## Data (org RLS, the class's org)
- `classes.chat_class_enabled boolean NOT NULL DEFAULT false` (`UPDATE` granted on that column).
- `chat_channels(id, org_id, class_id, kind 'class'|'dm', member_id NULL, last_message_id NULL, created_at)`: `kind = 'class'` exactly when `member_id` is null; unique `(class_id) WHERE kind = 'class'` and `(member_id) WHERE kind = 'dm'` (the DM part is reserved for T02); `(class_id, org_id) → classes` and `(member_id, class_id, org_id) → class_members`, both `ON DELETE CASCADE`. Grants: `SELECT`, `INSERT (id, org_id, class_id, kind, member_id)`, `UPDATE (last_message_id)`.
- `chat_messages(id uuid v7, org_id, class_id, channel_id, sender_id → accounts, client_id, body, file_id NULL, created_at, deleted_at NULL, deleted_by NULL → accounts)`: unique `(sender_id, client_id)`; `client_id` 1–64 characters, `body` ≤ 2,000; a live message has a body (or, from T03, a file), a tombstone neither; `(channel_id, class_id, org_id) → chat_channels ON DELETE CASCADE` (the class is the channel's). Indexes: `(channel_id, id)` (pages), `(deleted_by)` partial. `file_id` is reserved (T03 adds its foreign key and grant). Grants: `SELECT`, `INSERT (id, org_id, class_id, channel_id, sender_id, client_id, body)`, `UPDATE (body, deleted_at, deleted_by)`; no `DELETE`.
- Additive (a column with a default, two tables).

## API
`Cache-Control: no-store` on every answer. Dates are instants (RFC 3339). Access: the class's owner in the active org, or an active student member of the class; anyone else (another org, a colleague, a student of another class, a pending, rejected or removed member, an unknown id) `404`; the platform admin `403 forbidden` (no academic content); an impersonation reads, its writes are `403 read_only_impersonation`. A read-only class (archived class or org, inactive owner) is read; its writes are `409 class_read_only`.

| Route | Access | |
|---|---|---|
| `PUT /app/classes/{id}/chat-settings` `{class_enabled}` | Professor (owner) | `{chat}` as below. `class_enabled` is required (`400 invalid_settings`). On makes the class channel the first time. A change is audited `class.chat_settings_changed` `{class_enabled}` and told `chat.settings`; no change writes nothing. |
| `GET /app/classes/{id}/chat` | Academic | `{chat: {class_enabled, read_only, channels: [{id, kind, enabled, can_send}]}}`. `read_only` is `""` or `class_archived` / `org_archived` / `owner_inactive`. The owner gets the class channel on or off (once it exists); a student only while on. `can_send`: on, not read-only, not an impersonation. |
| `GET /app/chat/channels/{id}/messages?before=\|after=&limit=` | Academic | `{messages: [message], more}`. Keyset on the message id: `before` (or no cursor: the newest page) is **newest first**; `after` is **oldest first** (the live catch-up). `limit` 1–50, default 50 (`400 bad_limit`); a cursor is a message id (`400 bad_cursor`; both at once too). `more`: the page was cut at `limit`. |
| `POST /app/chat/channels/{id}/messages` `{client_id, body}` | Academic | `201 {message}`, or `200 {message}` for a resend. `400 invalid_client_id`, `invalid_body`; `403 chat_disabled`; `409 class_read_only`, `client_id_reused`; `429 rate_limited` with `Retry-After`. |
| `DELETE /app/chat/messages/{id}` | Academic | `204`. The sender's own message: the body goes, `deleted_at` and `deleted_by` stay, `chat.deleted` is told. `403 not_author`; the channel's rules as above (`403 chat_disabled` for a student while off, `409 class_read_only`). |

A **message**: `{id, channel_id, sender: {id, name, role}, mine, body, created_at, deleted}`; `role` `professor` or `student`; `name` the account's display name (no email, no photo); `deleted` `null` or `{at, by}` with `by` `author` (or `professor` from T04; `""` if that account is gone), and then `body` is `""`. A removed member's messages stay, with their name.

## Socket
`chat.send {channel_id, client_id, body}` (`Hub.Register`: `authz.Academic`, `Write`, no dedupe: `client_id` is the natural key). The ack is `{message}` or the REST error code (`not_found`, `chat_disabled`, `invalid_body`, …); the send limit answers `rate_limited` with the seconds to wait as its message (the hub's own per-connection `rate_limited` has no number). An invalid `data` is `invalid_message`.

Both paths run `chat.send`'s one function: authorize (org, impersonation), validate, take a limit slot, then one transaction: the channel and the caller's access, a resend, read-only, the switch, the channel's lock, the insert (`ON CONFLICT (sender_id, client_id) DO NOTHING`; losing a race to the same `client_id` answers as a resend), the channel's last id, and last the stored event.

## Events (stored, on `class:{class_id}`, ids only)
- `chat.message {channel, id}`: a new message (not on a resend). Readers fetch `?after=<their last id>`.
- `chat.deleted {channel, id}`: a tombstone; readers refetch that message's page.
- `chat.settings {class}`: the switch changed; readers refetch `GET /app/classes/{id}/chat`.

Bodies never go into the event log, so a deleted message never replays. The class topic holds the owner and the active students (`classes.Topics`); a removal emits `membership.changed` and resubscribes the member's sockets at once, so a removed member stops receiving (an event already queued to their socket before the resubscribe carries ids only, and its fetch is `404`).

## Rate limit
`CHAT_SEND_RATE` (default 20) messages per account per 10 seconds, REST and socket together.

## Data rights
- **A class purge** takes the channels (the class's cascade; a DM channel with its member's) and their messages (the channel's cascade). No change to `app_purge_class`.
- **A student's deletion** takes their messages (`sender_id ON DELETE CASCADE`, when `app_purge_student` deletes the account); `deleted_by` of a tombstone they made becomes `NULL`. M8-T06 turns this into a "compte supprimé" tombstone (decision 11) and adds the export.

## Tests
`internal/chat/chat_test.go`:
- `TestChatSettings`: off by default (owner, student, the class read); `400`, colleague and other org `404`, a student `403`, impersonation `403` (no channel made); on: the channel made once, audited once, one `chat.settings`; the student sees it; impersonation reads with `can_send` false; off: the student's list empty, the owner's kept; on again: the same channel; archived `409`, `read_only` said.
- `TestChatMessages`: a send (trimmed, CRLF), a resend `200` with the stored message (one row, one event, the payload ids only), the same `client_id` in another channel `409` without leaking; body and `client_id` checks (empty, 2,001, NUL, BEL, C1, spaces); newline and tab kept; the professor's message; keyset pages both ways, `more`, bad cursors and limit; ids in commit order; own delete (tombstone, one `chat.deleted`, again `204`), another's `403 not_author` (classmate and owner), impersonation `403`; a resend of a deleted message returns the tombstone; impersonation reads; off: students `403 chat_disabled` on read, send and delete, the owner reads and cannot send; on again: history back; read-only (archived class, archived org, inactive owner): reads, `409` on writes.
- `TestChatAccess`: the IDOR suite (`authztest.RunIDOR`) as another org's professor, a colleague, another class's student, a pending and a removed member, a student of the org outside the class, on all five routes, nothing leaked; the admin `403`; a member removed after writing `404` at once, their message kept with their name; `authztest.CheckRegistry` on the routes.
- `TestChatRateLimit`: 20 sends pass (resends do not count), the 21st `429` with `Retry-After`; a classmate still sends.
- `TestChatSendRollsBack`: a send whose transaction rolls back leaves no message and no event.
- `TestBody`: the normalization (CR, trim, RLM, ZWJ emoji) and refusals.

`internal/chat/socket_test.go` (`TestChatSocket`, the acceptance): a socket send reaches the owner's and the active students' sockets as `chat.message` on the class topic and not another class's student; a resend (socket and REST) stores one message and one event; refusals are acked with their code; a removed member's socket loses the class topic at once, gets no further message and `404`; the limit counts REST and socket together (the 21st `rate_limited` on both); impersonation's send refused.

Elsewhere: `internal/db/rls_test.go` (cross-tenant cases for both tables), `internal/attendance/purge_test.go` (a class and a DM channel with messages purged), `internal/attendance/deletion_test.go` (her messages go, others' stay, the tombstone she made keeps without her), `internal/server/server_test.go` (the access classes), `internal/server/impersonation_test.go` (`chat.send` refused under impersonation).

## Open
- **Late joiners read the whole history** of the class channel (it is the class's room).
- **A disabled student account** keeps its messages and name; its sessions end, so it reads nothing.
- **One instance:** the send limit and the hub assume one API instance (ROADMAP 2.5).
