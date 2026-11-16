-- The weekly timetable (M7-T06a): every query names org_id and the class.

-- A class's slots by weekday and start (bounded: 50 per class).
-- name: ListTimetableSlots :many
SELECT * FROM timetable_slots WHERE org_id = @org_id AND class_id = @class_id
ORDER BY weekday, starts_local, id
LIMIT 100;

-- name: CountTimetableSlots :one
SELECT count(*) FROM timetable_slots WHERE org_id = @org_id AND class_id = @class_id;

-- name: GetTimetableSlotForUpdate :one
SELECT * FROM timetable_slots WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR UPDATE;

-- name: GetTimetableSlotRoom :one
SELECT room FROM timetable_slots WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: CreateTimetableSlot :one
INSERT INTO timetable_slots (id, org_id, class_id, group_id, weekday, starts_local, minutes, room, active_from, active_to)
VALUES (@id, @org_id, @class_id, sqlc.narg(group_id), @weekday, @starts_local, @minutes, @room, @active_from, sqlc.narg(active_to))
RETURNING *;

-- name: UpdateTimetableSlot :one
UPDATE timetable_slots SET group_id = sqlc.narg(group_id), weekday = @weekday, starts_local = @starts_local, minutes = @minutes,
  room = @room, active_from = @active_from, active_to = sqlc.narg(active_to), updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id
RETURNING *;

-- name: DeleteTimetableSlot :execrows
DELETE FROM timetable_slots WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- A generated session deleted or edited by hand: its occurrence is never
-- generated again, nor removed by a slot change. Once.
-- name: SkipTimetableOccurrence :exec
INSERT INTO timetable_skips (slot_id, occurs_on, org_id, class_id)
VALUES (@slot_id, @occurs_on, @org_id, @class_id)
ON CONFLICT (slot_id, occurs_on) DO NOTHING;

-- The generation: one planned session per occurrence not generated yet
-- (the unique (slot_id, occurs_on)) nor skipped; its group and length are
-- the slot's, its late window the class's default, created by the class's
-- owner. Returns the new sessions' ids (none when everything existed).
-- name: InsertTimetableSessions :many
INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, planned_for, ends_at, late_after_minutes, secret, created_by, slot_id, occurs_on)
SELECT o.id, t.org_id, t.class_id, t.group_id, 'planned', o.planned_for, o.planned_for + make_interval(mins => t.minutes),
       c.default_late_after_minutes, o.secret, c.owner_id, t.id, o.occurs_on
FROM (SELECT i.id, sl.slot_id, d.occurs_on, p.planned_for, x.secret
      FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, ord)
      JOIN unnest(@slot_ids::uuid[]) WITH ORDINALITY AS sl (slot_id, ord) ON sl.ord = i.ord
      JOIN unnest(@occurs_on::date[]) WITH ORDINALITY AS d (occurs_on, ord) ON d.ord = i.ord
      JOIN unnest(@planned_for::timestamptz[]) WITH ORDINALITY AS p (planned_for, ord) ON p.ord = i.ord
      JOIN unnest(@secrets::bytea[]) WITH ORDINALITY AS x (secret, ord) ON x.ord = i.ord) AS o
JOIN timetable_slots t ON t.id = o.slot_id AND t.org_id = @org_id AND t.class_id = @class_id
JOIN classes c ON c.id = t.class_id AND c.org_id = @org_id
WHERE NOT EXISTS (SELECT 1 FROM timetable_skips k WHERE k.slot_id = o.slot_id AND k.occurs_on = o.occurs_on AND k.org_id = @org_id)
ON CONFLICT (slot_id, occurs_on) DO NOTHING
RETURNING id;

-- A slot's untouched future planned sessions (not started yet, not skipped,
-- no lab), deleted when the slot changes or goes. Planned sessions have no
-- records, marks or justifications.
-- name: DeleteUntouchedSlotSessions :many
DELETE FROM attendance_sessions s
WHERE s.org_id = @org_id AND s.class_id = @class_id AND s.slot_id = @slot_id::uuid AND s.status = 'planned' AND s.planned_for > @now::timestamptz
  AND NOT EXISTS (SELECT 1 FROM timetable_skips k WHERE k.slot_id = s.slot_id AND k.occurs_on = s.occurs_on AND k.org_id = @org_id)
  AND NOT EXISTS (SELECT 1 FROM labs l WHERE l.session_id = s.id AND l.org_id = @org_id)
RETURNING s.id;

-- The sweeper's prune: the class's generated sessions never opened whose
-- end is more than a day past (no lab, no record), a bounded batch per
-- run. Sessions planned by hand (slot_id NULL) stay.
-- name: PruneStaleTimetableSessions :many
DELETE FROM attendance_sessions s
WHERE s.id IN (
  SELECT x.id FROM attendance_sessions x
  WHERE x.org_id = @org_id AND x.class_id = @class_id AND x.slot_id IS NOT NULL AND x.status = 'planned'
    AND x.ends_at < @before::timestamptz
    AND NOT EXISTS (SELECT 1 FROM labs l WHERE l.session_id = x.id AND l.org_id = @org_id)
    AND NOT EXISTS (SELECT 1 FROM attendance_records r WHERE r.session_id = x.id AND r.org_id = @org_id)
  ORDER BY x.ends_at
  LIMIT @lim::integer)
  AND s.org_id = @org_id AND s.status = 'planned'
RETURNING s.id;

-- The sweeper's batch: writable classes with an active slot, across orgs
-- (SECURITY DEFINER, migration 00089).
-- name: TimetableClasses :many
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id
FROM app_timetable_classes(@from_date::date, sqlc.narg(after)::uuid, @lim::integer) AS d (class_id, org_id);

-- The sweeper's per-class context in its org's scope: the class, share-
-- locked (ordered with an archive, a slot change or a session's delete,
-- which lock it for update), whether it is read-only now, and its org's
-- zone.
-- name: TimetableClassContext :one
SELECT c.id, c.org_id, o.timezone,
       (c.archived_at IS NOT NULL OR o.archived_at IS NOT NULL OR a.status <> 'active' OR om.status IS DISTINCT FROM 'active')::boolean AS read_only
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
WHERE c.id = @id AND c.org_id = @org_id
FOR SHARE OF c;
