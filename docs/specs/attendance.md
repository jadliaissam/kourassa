# Attendance sessions (M1-T10)

Code: `backend/internal/attendance`, migration `00018_attendance.sql`, queries `internal/db/queries/attendance.sql`; sweeper task `attendance.close_due` (`cmd/kourassa/background.go`); web `web/src/workspace/attendance-api.ts`, `web/src/pages/ClassAttendance.tsx`. Check-in (M1-T11), the projector (M1-T12), the student's check-in (M1-T13) and the live roster (M1-T14) build on it.

## Data
- `attendance_sessions(id, org_id, class_id, group_id, status, planned_for, opened_at, ends_at, late_after_minutes, secret, created_by, closed_by, closed_at, created_at, updated_at)`.
  - `group_id` is a group of the class (composite FK `(group_id, class_id, org_id)`; migration 00018 adds `UNIQUE (id, class_id, org_id)` on `class_groups`), or NULL for the whole class. A group with sessions cannot be deleted: `DELETE …/groups/{id}` answers `409 group_has_sessions`.
  - `status`: `planned` (`planned_for` set, not opened), `open` (`opened_at` set), `closed` (`closed_at` set; `closed_by` NULL when the sweeper closed it). `ends_at` is after the start.
  - One open session per group of a class, and one for the whole class (unique index `attendance_sessions_one_open`, NULLS NOT DISTINCT): `409 session_open`. A whole-class session and a group session can be open together.
  - `late_after_minutes` (0–120) is copied from the class default and editable; M1-T11 marks a check-in late after it.
  - `secret`: 32 random bytes, the check-in tokens' HMAC key (M1-T11). Never in an API response or an event.
- `attendance_records(session_id, member_id, class_id, org_id, status, checked_in_at, source, corrected_by, correction_reason, created_at, updated_at)`, key `(session_id, member_id)`; composite FKs keep the session and the member in the same class and org. `status` `present`, `late`, `absent`, `excused`; `source` `qr`, `code`, `manual`, `auto_close`. M1-T10 writes only the absent records of a close (`auto_close`).
- Org RLS on both tables. `kourassa_app`: sessions `SELECT, INSERT, DELETE` (the query deletes only a planned one) and column `UPDATE` (not `org_id`, `class_id`, `secret`, `created_by`); records `SELECT, INSERT` and column `UPDATE` (no `DELETE`: a correction is an update, M1-T17).

## API (Professor, the class's owner, active org)
| Route | Behaviour |
|---|---|
| `GET /app/classes/{id}/attendance/sessions` | `{sessions}`: the open ones, then the planned ones by date (100 at most), with `group_name`, `group_kind` and record counts (`present`, `late`, `absent`, `excused`). Closed sessions are listed by the Attendance tab (M1-T18). |
| `POST /app/classes/{id}/attendance/sessions` `{group_id?, minutes?, late_after_minutes?, planned_for?}` | `201 {session}`. Without `planned_for`: **start now**, `ends_at` = now + `minutes` (default: the class's `default_session_minutes`, 10–480). With it: **planned** for that wall-clock `YYYY-MM-DDTHH:MM` in the org's time zone, in the future. |
| `PUT …/sessions/{sessionId}` `{minutes?, late_after_minutes?, planned_for?, group_id?}` | Before or during the session: `minutes` is the length from its start (planned or opened), so it moves the end; a new end of an open session must be after now (`400 ends_in_past`: close it instead); a due session the sweeper has not closed yet still takes other changes. `planned_for` and `group_id` only while planned (`409 session_not_planned`); the stored start is accepted even once past, a new one must be in the future. An unchanged save writes nothing. The web app sends only the fields the professor changed. |
| `POST …/sessions/{sessionId}/open` | A planned session opens now and keeps its length. |
| `POST …/sessions/{sessionId}/close` | An open session closes now; absent records as below. `409 session_not_open` for a planned one (delete it), `409 session_closed` for a closed one. |
| `DELETE …/sessions/{sessionId}` | A planned session only (`409 session_not_planned`); `204`. |

Errors: `400 invalid_minutes`, `invalid_late_after_minutes`, `invalid_group`, `invalid_planned_for`, `planned_in_past`, `ends_in_past`; `409 session_open`, `session_closed`, `session_not_planned`, `session_not_open`, `class_read_only` (every write checks the class's read-only predicate, `docs/specs/classes.md`); `404` for another professor's class or another class's session. Admin and students `403`; an impersonation reads and is refused writes.

Audit (org set, target the class, meta the session): `attendance.session_started` (and group), `attendance.session_planned`, `attendance.session_updated` (changed fields), `attendance.session_opened`, `attendance.session_closed` (and the absent count), `attendance.session_deleted`. The sweeper's auto-close is not audited (no actor): `closed_by` NULL records it. The admin audit filter has a "Présence" family.

## Closing and the sweeper
- A close (by the professor or the sweeper) is one transaction: the session goes from `open` to `closed` (the `UPDATE … WHERE status = 'open'` is the guard), then every **active** member of the session's group (of the class when it has none) without a record gets `absent` / `auto_close` (`INSERT … ON CONFLICT DO NOTHING`, so a check-in or a professor's mark stays). A pending or removed member gets nothing.
- The sweeper task `attendance.close_due` runs every 15 s (`attendance.CloseEvery`): a session closes at most ~16 s after its `ends_at` (ROADMAP: ≤ 1 min). It reads the due sessions across orgs through `app_due_attendance_sessions(now, limit)` (SECURITY DEFINER; ids and orgs only, 200 per run; `now` is capped at the database's clock plus one minute, so it lists only sessions that are due), then closes each in its own transaction in its org's scope, with `ends_at <= now` checked again, so a session the professor just extended stays open. Exactly once: two replicas (also kept apart by the sweeper's advisory lock), a retry or the professor racing it find the session closed and write nothing.
- An archived or read-only class's open session still closes at its end. A session that fails to close is logged with its id and retried on the next run.
- A planned session never opens or expires by itself: the professor opens or deletes it (the list shows at most 100; M1-T18 lists past ones).

## Time and time zones
- `ends_at` is the start plus the length, in absolute time: a session that spans a clock change closes after exactly its length. Only a planned start is a wall-clock time; it is read in the org's zone (`orgs.timezone`, `Africa/Casablanca` by default) with the tzdata embedded in the binary (`time/tzdata`).
- **Morocco's clock (tzdata in Go 1.27):** +01 with +00 during Ramadan up to 2026; on 2026-09-20 Casablanca moved to +00 for good. The tests use the last Ramadan shift (2026-03-22 02:00Z, +00 → +01). Browsers whose ICU data predates that change still show +01 after 2026-09-20: the server is right, and the page's times follow the browser's tzdata until it updates. So an edit never resends an unchanged start. The `attendance` package imports `time/tzdata`, so its tests check the embedded data, not the host's.

## Realtime
- Each start, plan, change, open, close (including the auto-close) and delete emits the stored event `attendance.session` (`{session, status}`; `deleted` for a delete) on the class's `class:` topic, in the same transaction. The web app refetches the class's session list on it (`attendance-api.ts`), so the professor's other screens follow.

## Web
- Class header: "Démarrer une séance" (disabled on an archived class) opens a dialog: group (the whole class or one group), now or later (date and time in the org's zone), length and late window with the class defaults. After a start or plan, the page goes to the Présence tab (`?tab=attendance`).
- Présence tab: the open sessions (group, "En cours", from–to, late window, present and late counts; Modifier, Clore la séance after a confirmation) then the planned ones (date, length; Ouvrir maintenant, Modifier, Supprimer after a confirmation); "Démarrer ou planifier". The sessions list and the grid come with M1-T18.

## Tests
- `internal/db/rls_test.go`: `attendance_sessions` and `attendance_records` in the cross-tenant harness.
- `internal/attendance/attendance_test.go`: the journey (defaults, one open session per group, validation, end change during the session, close writes absent rows only for the group's members without a record, closed refusals, group with sessions kept, audits, events, no secret in responses); planned sessions (org-zone start, past and malformed starts, update keeps the length, open keeps the length, delete only planned); `TestAutoCloseWritesAbsentOnce` (not before the end; four concurrent runs and a fifth: absent rows and the event once, `closed_by` NULL); `TestRamadanShift` (planned across the 2026-03-22 change, closes at 03:30Z, not a second before); access (`RunIDOR` for another org's professor, a student, the admin; another class's session; impersonation read-only; archived class refuses a start and is still auto-closed).
- `web/src/pages/ClassAttendance.test.tsx`; `e2e/tests/classes.spec.ts` (mail catcher: the class journey starts and closes a session).
