-- Attendance sessions and records (M1-T10): every query names org_id and the class.

-- name: CreateAttendanceSession :one
INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, planned_for, opened_at, ends_at, late_after_minutes, secret, created_by)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(class_id), sqlc.narg(group_id), sqlc.arg(status), sqlc.narg(planned_for), sqlc.narg(opened_at),
        sqlc.arg(ends_at), sqlc.arg(late_after_minutes), sqlc.arg(secret), sqlc.arg(created_by))
RETURNING *;

-- A session that already took place, recorded afterwards: created closed,
-- opened at its start and closed at its end by the professor who records it.
-- name: CreatePastAttendanceSession :one
INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_by, closed_at)
VALUES (sqlc.arg(id), sqlc.arg(org_id), sqlc.arg(class_id), sqlc.narg(group_id), 'closed', sqlc.arg(opened_at)::timestamptz, sqlc.arg(ends_at)::timestamptz,
        sqlc.arg(late_after_minutes), sqlc.arg(secret), sqlc.arg(created_by)::uuid, sqlc.arg(created_by)::uuid, sqlc.arg(ends_at)::timestamptz)
RETURNING *;

-- name: GetAttendanceSessionForUpdate :one
SELECT * FROM attendance_sessions WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR NO KEY UPDATE;

-- A class's open and planned sessions with their group, timetable room and
-- record counts: open first, then planned by date (bounded). A generated
-- planned session (M7-T06a) leaves the list once it ended before
-- stale_before (the sweeper prunes it); one planned by hand stays. A
-- cancelled one (H-T01s) is listed with the planned ones until it ended
-- before stale_before, generated or not.
-- name: ListCurrentAttendanceSessions :many
SELECT s.id, s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind, s.status, s.planned_for, s.opened_at, s.ends_at,
       s.late_after_minutes, s.closed_at, s.created_at, s.slot_id, coalesce(t.room, '')::text AS room,
       (s.auto_opened_at IS NOT NULL)::boolean AS auto_opened, (s.to_verify_at IS NOT NULL AND s.verified_at IS NULL)::boolean AS to_verify,
       s.cancelled_at, s.cancel_reason,
       count(r.member_id) FILTER (WHERE r.status = 'present') AS present,
       count(r.member_id) FILTER (WHERE r.status = 'late') AS late,
       count(r.member_id) FILTER (WHERE r.status = 'absent') AS absent,
       count(r.member_id) FILTER (WHERE r.status = 'excused') AS excused
FROM attendance_sessions s
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
-- A generated session's slot (M7-T06a): its room.
LEFT JOIN timetable_slots t ON t.id = s.slot_id AND t.org_id = s.org_id
LEFT JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id
WHERE s.org_id = @org_id AND s.class_id = @class_id
  AND (s.status = 'open' OR (s.status = 'planned' AND (s.slot_id IS NULL OR s.ends_at > @stale_before::timestamptz))
       OR (s.status = 'cancelled' AND s.ends_at > @stale_before::timestamptz))
GROUP BY s.id, g.name, g.kind, t.room
ORDER BY s.status <> 'open', coalesce(s.opened_at, s.planned_for), s.id
LIMIT 100;

-- name: UpdateAttendanceSession :one
UPDATE attendance_sessions SET group_id = sqlc.narg(group_id), planned_for = sqlc.narg(planned_for), ends_at = sqlc.arg(ends_at),
  late_after_minutes = sqlc.arg(late_after_minutes), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id)
RETURNING *;

-- A planned session opens now, keeping its length.
-- name: OpenAttendanceSession :one
UPDATE attendance_sessions SET status = 'open', opened_at = sqlc.arg(now)::timestamptz,
  ends_at = sqlc.arg(now)::timestamptz + (ends_at - planned_for), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id) AND status = 'planned'
RETURNING *;

-- The sweeper's auto-open (UX5-T01s): a planned session of a switched-on class
-- opens, keeping its planned end. It counts as opened at its planned start when
-- the open is prompt (within a minute of it), else now: a switch turned on
-- mid-slot must not make everyone late. auto_opened_at records it (information
-- only; it does not flag the session). status = 'planned' makes a manual open or
-- a delete that won the race a no-row result. The window is re-checked here:
-- planned_for <= now < ends_at.
-- name: AutoOpenAttendanceSession :one
UPDATE attendance_sessions SET status = 'open',
  opened_at = CASE WHEN sqlc.arg(now)::timestamptz - planned_for <= interval '1 minute' THEN planned_for ELSE sqlc.arg(now)::timestamptz END,
  auto_opened_at = sqlc.arg(now)::timestamptz, updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND status = 'planned'
  AND planned_for <= sqlc.arg(now)::timestamptz AND ends_at > sqlc.arg(now)::timestamptz
RETURNING *;

-- The sweeper's batch (UX5-T01s): planned sessions of auto-open classes whose
-- start has come, across orgs (SECURITY DEFINER, migration 00129).
-- name: DueAutoOpenSessions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_auto_open_attendance_sessions(@now::timestamptz, @lim::integer) AS d (id, org_id);

-- Re-checks, in the auto-open's transaction, that the session's class still
-- has the switch on and is writable; FOR SHARE orders it with the owner's
-- switch change, an archive and a manual open (FOR NO KEY UPDATE).
-- name: AutoOpenClassState :one
SELECT c.attendance_auto_open AS auto_open,
       (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL OR a.status <> 'active' OR om.status IS DISTINCT FROM 'active')::boolean AS read_only
FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN orgs o ON o.id = s.org_id
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id
WHERE s.id = @id AND s.org_id = @org_id
FOR SHARE OF c;

-- The sweeper's close flags the session "to verify" when nobody checked in
-- (no present or late record; absent and excused ones do not count) and the
-- class was writable. Called in the close's transaction, the class locked.
-- name: FlagSessionToVerify :execrows
UPDATE attendance_sessions s SET to_verify_at = sqlc.arg(now)::timestamptz, verified_at = NULL, updated_at = now()
WHERE s.id = sqlc.arg(id) AND s.org_id = sqlc.arg(org_id) AND s.status = 'closed' AND s.closed_by IS NULL
  AND NOT EXISTS (SELECT 1 FROM attendance_records r WHERE r.session_id = s.id AND r.org_id = s.org_id AND r.status IN ('present', 'late'))
  AND EXISTS (SELECT 1 FROM classes c
              JOIN orgs o ON o.id = c.org_id
              JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
              JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id AND om.status = 'active'
              WHERE c.id = s.class_id AND c.org_id = s.org_id AND c.archived_at IS NULL AND o.archived_at IS NULL AND a.status = 'active');

-- The professor confirms a flagged session (verify, a mark, a correction, a
-- close by hand). Only a flagged, unconfirmed one changes: no row otherwise.
-- name: VerifyAttendanceSession :one
UPDATE attendance_sessions SET verified_at = sqlc.arg(now)::timestamptz, updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id)
  AND to_verify_at IS NOT NULL AND verified_at IS NULL
RETURNING *;

-- Closes an open session once: a second close (or the sweeper racing the
-- professor) finds it closed and changes nothing. due_only keeps a session
-- the professor extended past now open.
-- name: CloseAttendanceSession :one
UPDATE attendance_sessions SET status = 'closed', closed_at = sqlc.arg(now)::timestamptz, closed_by = sqlc.narg(closed_by), updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND status = 'open' AND (NOT sqlc.arg(due_only)::boolean OR ends_at <= sqlc.arg(now)::timestamptz)
RETURNING *;

-- Every active member of the session's group (of the class when it has no
-- group) without a record gets an absent one; ON CONFLICT keeps a record a
-- check-in or a professor already wrote.
-- name: WriteAbsentRecords :execrows
INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
SELECT sqlc.arg(session_id)::uuid, m.id, m.class_id, m.org_id, 'absent', 'auto_close'
FROM class_members m
WHERE m.org_id = sqlc.arg(org_id) AND m.class_id = sqlc.arg(class_id) AND m.status = 'active'
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
        SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = sqlc.narg(group_id)::uuid))
ON CONFLICT (session_id, member_id) DO NOTHING;

-- A planned session a lab belongs to is kept (M4-T01a): the lab names it.
-- The owner cancels a planned or open session before its end (H-T01s), for
-- good. The guard is the route's checks again: a close (by the professor or
-- the sweeper), an open or the end passing since the row was read leaves it
-- as it is (no row).
-- name: CancelAttendanceSession :one
UPDATE attendance_sessions SET status = 'cancelled', cancelled_at = sqlc.arg(now)::timestamptz, cancelled_by = sqlc.arg(cancelled_by)::uuid,
  cancel_reason = sqlc.arg(reason)::text, updated_at = now()
WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) AND class_id = sqlc.arg(class_id)
  AND status IN ('planned', 'open') AND ends_at > sqlc.arg(now)::timestamptz
RETURNING *;

-- name: AttendanceSessionHasLabs :one
SELECT EXISTS (SELECT 1 FROM labs WHERE session_id = @id AND org_id = @org_id)::boolean;

-- name: DeletePlannedAttendanceSession :execrows
DELETE FROM attendance_sessions WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND status = 'planned';

-- The sweeper's batch: open sessions past their end, across orgs
-- (SECURITY DEFINER, migration 00018).
-- name: DueAttendanceSessions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_due_attendance_sessions(@now::timestamptz, @lim::integer) AS d (id, org_id);

-- The sweeper's other batch (M1-T22): open sessions of read-only classes,
-- across orgs (SECURITY DEFINER, migration 00030).
-- name: ReadOnlyOpenSessions :many
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id
FROM app_read_only_open_sessions(@lim::integer) AS d (id, org_id);

-- Re-checks, in the close's transaction, that the session's class is still
-- read-only (a class unarchived or an owner reactivated since the batch was
-- read keeps its session open). FOR SHARE orders it with an archive or
-- unarchive, which lock the class for update.
-- name: SessionClassReadOnly :one
SELECT (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL OR a.status <> 'active' OR om.status IS DISTINCT FROM 'active')::boolean AS read_only
FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN orgs o ON o.id = s.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id
WHERE s.id = @id AND s.org_id = @org_id
FOR SHARE OF c;

-- name: CountAttendanceRecords :many
SELECT status, count(*) FROM attendance_records WHERE org_id = @org_id AND session_id = @session_id GROUP BY status ORDER BY status;

-- Check-in (M1-T11): the session (share-locked, so a close waits for the
-- check-in and the check-in for the close), its class's read-only inputs and
-- the student's membership, in one round trip. member_id is NULL when the
-- account is not a member of the class.
-- name: GetCheckInContext :one
SELECT s.id, s.class_id, s.group_id, s.status, s.opened_at, s.ends_at, s.late_after_minutes, s.secret,
       c.title AS class_title, c.qr_step_seconds, c.projector_show_names, coalesce(g.name, '')::text AS group_name,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       m.id AS member_id, coalesce(m.status, '')::text AS member_status,
       (s.group_id IS NULL OR EXISTS (
         SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = s.org_id AND mg.group_id = s.group_id))::boolean AS in_group
FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN orgs o ON o.id = s.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = s.org_id AND om.professor_id = c.owner_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN class_members m ON m.class_id = s.class_id AND m.org_id = s.org_id AND m.account_id = @account_id
WHERE s.id = @id AND s.org_id = @org_id
FOR SHARE OF s;

-- A check-in writes the record once: a second one (or a record the
-- professor wrote first) changes nothing and returns the record as it is,
-- in the same statement (the no-op update is what makes RETURNING see it).
-- inserted is false then (an updated row has an xmax).
-- name: CheckIn :one
INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source, check_in_ip, check_in_user_agent, check_in_device)
VALUES (@session_id, @member_id, @class_id, @org_id, @status, @checked_in_at, @source, sqlc.narg(check_in_ip), sqlc.narg(check_in_user_agent), sqlc.narg(check_in_device))
ON CONFLICT (session_id, member_id) DO UPDATE SET status = attendance_records.status
RETURNING *, (xmax = 0)::boolean AS inserted;

-- The pre-login ticket's token check (SECURITY DEFINER, migration 00019):
-- an open session by id, across orgs.
-- name: CheckInSession :one
SELECT d.ends_at::timestamptz AS ends_at, d.secret::bytea AS secret, d.qr_step_seconds::integer AS qr_step_seconds
FROM app_check_in_session(@id::uuid) AS d (ends_at, secret, qr_step_seconds);

-- The professor's projector code (M1-T12 streams it).
-- name: GetAttendanceSession :one
SELECT s.*, c.qr_step_seconds FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
WHERE s.id = @id AND s.org_id = @org_id AND s.class_id = @class_id;

-- The projector (M1-T12): the owner's session with its class and group.
-- name: GetProjectorSession :one
SELECT s.id, s.class_id, s.status, s.opened_at, s.ends_at, s.late_after_minutes, s.secret,
       c.title AS class_title, c.qr_step_seconds, c.projector_show_names, coalesce(g.name, '')::text AS group_name,
       c.archived_at AS class_archived_at,
       (s.auto_opened_at IS NOT NULL)::boolean AS auto_opened, (s.to_verify_at IS NOT NULL AND s.verified_at IS NULL)::boolean AS to_verify
FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE s.id = @id AND s.org_id = @org_id AND c.owner_id = @owner_id;

-- The projector's ticker: the latest check-ins with the student's name
-- (bounded), and the counts.
-- name: ProjectorCheckIns :many
SELECT r.status, r.checked_in_at, a.display_name, a.display_name_ar
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = r.org_id
WHERE r.org_id = @org_id AND r.session_id = @session_id AND r.status IN ('present', 'late') AND r.checked_in_at IS NOT NULL
ORDER BY r.checked_in_at DESC, r.member_id
LIMIT 30;

-- A student's open sessions in one class (M1-T13): the sessions of their
-- groups (or of the whole class) that are open and not past their end, with
-- their own record when they have one. Only an active member gets any.
-- name: MyOpenSessions :many
SELECT s.id, s.opened_at, s.ends_at, s.late_after_minutes,
       coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind,
       r.status AS record_status, r.checked_in_at AS record_checked_in_at, r.source AS record_source
FROM class_members m
JOIN attendance_sessions s ON s.class_id = m.class_id AND s.org_id = m.org_id
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
LEFT JOIN attendance_records r ON r.session_id = s.id AND r.member_id = m.id AND r.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.account_id = @account_id AND m.status = 'active'
  AND s.status = 'open' AND s.ends_at > @now::timestamptz
  AND (s.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))
ORDER BY s.opened_at, s.id
LIMIT 10;

-- The live roster (M1-T14): the session's expected students (active members
-- of its group, or of the class) with their record, by name (bounded).
-- name: SessionRoster :many
SELECT m.id AS member_id, app_name(a.display_name, a.display_name_ar) AS display_name, r.status, r.checked_in_at, r.source
FROM attendance_sessions s
JOIN class_members m ON m.class_id = s.class_id AND m.org_id = s.org_id AND m.status = 'active'
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
LEFT JOIN attendance_records r ON r.session_id = s.id AND r.member_id = m.id AND r.org_id = s.org_id
WHERE s.id = @session_id AND s.org_id = @org_id
  AND (s.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = s.org_id AND mg.group_id = s.group_id))
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT 2000;

-- One member as the professor's manual mark sees it (M1-T14): whether it is
-- expected in the session.
-- name: GetSessionMember :one
SELECT m.id, m.status, app_name(a.display_name, a.display_name_ar) AS display_name, c.projector_show_names,
       (s.group_id IS NULL OR EXISTS (
         SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = s.org_id AND mg.group_id = s.group_id))::boolean AS in_group
FROM attendance_sessions s
JOIN classes c ON c.id = s.class_id AND c.org_id = s.org_id
JOIN class_members m ON m.class_id = s.class_id AND m.org_id = s.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE s.id = @session_id AND s.org_id = @org_id AND m.id = @member_id;

-- A student's record in a session, if any (M1-T17: the correction's "from").
-- name: GetAttendanceRecord :one
SELECT * FROM attendance_records WHERE session_id = @session_id AND member_id = @member_id AND org_id = @org_id;

-- The professor's correction (M1-T17): any status, with the reason; a
-- student without a record gets one (source manual, no check-in time).
-- name: CorrectAttendanceRecord :one
INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source, corrected_by, correction_reason)
VALUES (@session_id, @member_id, @class_id, @org_id, @status, 'manual', @corrected_by, @reason)
ON CONFLICT (session_id, member_id) DO UPDATE
SET status = excluded.status, corrected_by = excluded.corrected_by, correction_reason = excluded.correction_reason, updated_at = now()
RETURNING *;

-- The advisory notes of a session's check-ins (M1-T17 flags), in time order.
-- name: SessionCheckInNotes :many
SELECT r.member_id, app_name(a.display_name, a.display_name_ar) AS display_name, r.check_in_ip AS ip, r.check_in_device AS device, r.checked_in_at
FROM attendance_records r
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id
JOIN accounts a ON a.id = m.account_id AND a.org_id = r.org_id
WHERE r.org_id = @org_id AND r.session_id = @session_id AND r.source IN ('qr', 'code') AND r.status IN ('present', 'late') AND r.checked_in_at IS NOT NULL
ORDER BY r.checked_in_at, r.member_id
LIMIT 2000;

-- The Attendance tab's past sessions (M1-T18): closed ones, newest first,
-- keyset by (opened_at, id); with a group, that group's and the whole
-- class's sessions. The page is chosen first, then counted (only its
-- sessions' records are read).
-- name: ListPastAttendanceSessions :many
SELECT p.id, p.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind, p.status, p.planned_for, p.opened_at, p.ends_at,
       p.late_after_minutes, p.closed_at, p.created_at, p.slot_id,
       (p.auto_opened_at IS NOT NULL)::boolean AS auto_opened, (p.to_verify_at IS NOT NULL AND p.verified_at IS NULL)::boolean AS to_verify,
       c.present, c.late, c.absent, c.excused
FROM (
  SELECT s.* FROM attendance_sessions s
  WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status = 'closed'
    AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL)
    AND (sqlc.narg(before_at)::timestamptz IS NULL OR (s.opened_at, s.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
  ORDER BY s.opened_at DESC, s.id DESC
  LIMIT @lim
) p
LEFT JOIN class_groups g ON g.id = p.group_id AND g.org_id = p.org_id
CROSS JOIN LATERAL (
  SELECT count(*) FILTER (WHERE r.status = 'present') AS present,
         count(*) FILTER (WHERE r.status = 'late') AS late,
         count(*) FILTER (WHERE r.status = 'absent') AS absent,
         count(*) FILTER (WHERE r.status = 'excused') AS excused
  FROM attendance_records r WHERE r.session_id = p.id AND r.org_id = p.org_id
) c
ORDER BY p.opened_at DESC, p.id DESC;

-- The same, only the closed sessions the system acted on that the professor
-- has not confirmed (the "à vérifier" filter; the literal predicate is the
-- partial index's, UX5-T01s).
-- name: ListPastToVerifySessions :many
SELECT p.id, p.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind, p.status, p.planned_for, p.opened_at, p.ends_at,
       p.late_after_minutes, p.closed_at, p.created_at, p.slot_id,
       (p.auto_opened_at IS NOT NULL)::boolean AS auto_opened, (p.to_verify_at IS NOT NULL AND p.verified_at IS NULL)::boolean AS to_verify,
       c.present, c.late, c.absent, c.excused
FROM (
  SELECT s.* FROM attendance_sessions s
  WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status = 'closed'
    AND s.to_verify_at IS NOT NULL AND s.verified_at IS NULL
    AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL)
    AND (sqlc.narg(before_at)::timestamptz IS NULL OR (s.opened_at, s.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
  ORDER BY s.opened_at DESC, s.id DESC
  LIMIT @lim
) p
LEFT JOIN class_groups g ON g.id = p.group_id AND g.org_id = p.org_id
CROSS JOIN LATERAL (
  SELECT count(*) FILTER (WHERE r.status = 'present') AS present,
         count(*) FILTER (WHERE r.status = 'late') AS late,
         count(*) FILTER (WHERE r.status = 'absent') AS absent,
         count(*) FILTER (WHERE r.status = 'excused') AS excused
  FROM attendance_records r WHERE r.session_id = p.id AND r.org_id = p.org_id
) c
ORDER BY p.opened_at DESC, p.id DESC;

-- How many past sessions are to verify (UX5-T01s), with the same group filter.
-- name: CountPastToVerifySessions :one
SELECT count(*) FROM attendance_sessions s
WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status = 'closed'
  AND s.to_verify_at IS NOT NULL AND s.verified_at IS NULL
  AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL);

-- The grid's columns (M1-T18): the latest opened sessions (open or closed;
-- a cancelled one is not a column, H-T01s).
-- name: GridSessions :many
SELECT s.id, s.group_id, coalesce(g.name, '')::text AS group_name, coalesce(g.kind, '')::text AS group_kind, s.status, s.opened_at,
       (s.auto_opened_at IS NOT NULL)::boolean AS auto_opened, (s.to_verify_at IS NOT NULL AND s.verified_at IS NULL)::boolean AS to_verify
FROM attendance_sessions s
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status IN ('open', 'closed')
  AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL)
ORDER BY s.opened_at DESC, s.id DESC
LIMIT @lim;

-- The grid's rows: the class's active students (of a group), by name.
-- name: GridStudents :many
SELECT m.id AS member_id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = sqlc.narg(group_id)::uuid))
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT @lim;

-- The grid's cells: the records of the given sessions.
-- name: GridRecords :many
SELECT session_id, member_id, status FROM attendance_records
WHERE org_id = @org_id AND class_id = @class_id AND session_id = ANY(@session_ids::uuid[]);

-- The active members' groups (who is expected in an open group session),
-- bounded like the grid's rows (a member is in a few groups).
-- name: ClassMemberGroups :many
SELECT mg.member_id, mg.group_id FROM member_groups mg
JOIN class_members m ON m.id = mg.member_id AND m.org_id = mg.org_id
WHERE mg.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
LIMIT 10000;

-- Attendance stats (M1-T19): per active student of the class (of a group),
-- their records' counts over the closed sessions (an open one has no absent
-- records yet) of the class, or, with a group, of that group and the whole
-- class (as the grid).
-- name: StudentAttendanceTotals :many
SELECT m.id AS member_id, app_name(a.display_name, a.display_name_ar) AS display_name,
       count(r.member_id) FILTER (WHERE r.status = 'present')::int AS present,
       count(r.member_id) FILTER (WHERE r.status = 'late')::int AS late,
       count(r.member_id) FILTER (WHERE r.status = 'absent')::int AS absent,
       count(r.member_id) FILTER (WHERE r.status = 'excused')::int AS excused
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
LEFT JOIN (attendance_records r JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed'
           AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL))
  ON r.member_id = m.id AND r.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = sqlc.narg(group_id)::uuid))
GROUP BY m.id, a.id
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT 2000;

-- Per group of the class: its active members' records at the group's own
-- closed sessions and the whole class's.
-- name: GroupAttendanceTotals :many
SELECT g.id AS group_id, g.kind, g.name,
       count(r.member_id) FILTER (WHERE r.status IN ('present', 'late'))::int AS came,
       count(r.member_id) FILTER (WHERE r.status = 'absent')::int AS absent
FROM class_groups g
LEFT JOIN member_groups mg ON mg.group_id = g.id AND mg.org_id = g.org_id
LEFT JOIN class_members m ON m.id = mg.member_id AND m.org_id = mg.org_id AND m.status = 'active'
LEFT JOIN (attendance_records r JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed')
  ON r.member_id = m.id AND r.org_id = g.org_id AND (s.group_id = g.id OR s.group_id IS NULL)
WHERE g.org_id = @org_id AND g.class_id = @class_id
GROUP BY g.id, g.kind, g.name
ORDER BY g.kind, g.name, g.id
LIMIT 200;

-- The absence trend: the latest closed sessions (of a group, with the
-- whole class's), with their absences and records.
-- name: AbsenceTrend :many
SELECT s.id, s.opened_at, coalesce(g.name, '')::text AS group_name,
       (SELECT count(*) FROM attendance_records r WHERE r.session_id = s.id AND r.org_id = s.org_id AND r.status = 'absent')::int AS absent,
       (SELECT count(*) FROM attendance_records r WHERE r.session_id = s.id AND r.org_id = s.org_id AND r.status <> 'excused')::int AS counted
FROM attendance_sessions s
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.status = 'closed'
  AND (sqlc.narg(group_id)::uuid IS NULL OR s.group_id = sqlc.narg(group_id)::uuid OR s.group_id IS NULL)
ORDER BY s.opened_at DESC, s.id DESC
LIMIT 30;
