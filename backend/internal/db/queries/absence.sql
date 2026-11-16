-- Absence alerts (M7-T07a, docs/specs/attendance.md "Absence alerts (M7-T07)").

-- An evaluation is three statements over the class's active members (all
-- of them, or those of member_ids), whatever their number:
-- AbsenceCounts reads each one's count (their absent records over the
-- class's closed sessions, as StudentAttendanceTotals counts them);
-- RearmAbsenceAlerts deletes the levels now above a count; FireAbsenceAlerts
-- records the levels reached (ON CONFLICT DO NOTHING: a level already
-- recorded, by this or a racing transaction, is not returned, so it is told
-- once).
-- name: AbsenceCounts :many
SELECT m.id AS member_id, m.account_id, a.display_name, a.status AS account_status, count(r.member_id)::integer AS absent
FROM class_members m
JOIN accounts a ON a.id = m.account_id
LEFT JOIN (attendance_records r JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed')
  ON r.member_id = m.id AND r.org_id = m.org_id AND r.status = 'absent'
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
  AND (sqlc.narg(member_ids)::uuid[] IS NULL OR m.id = ANY (sqlc.narg(member_ids)::uuid[]))
GROUP BY m.id, m.account_id, a.display_name, a.status
ORDER BY m.id;

-- The rows (member_ids[i], levels[i]) go: those levels are re-armed.
-- name: RearmAbsenceAlerts :execrows
DELETE FROM absence_alerts x
USING generate_subscripts(@member_ids::uuid[], 1) AS g (i)
WHERE x.member_id = (@member_ids::uuid[])[g.i] AND x.level = (@levels::text[])[g.i]
  AND x.org_id = @org_id AND x.class_id = @class_id;

-- The levels (member_ids[i], levels[i]) reached, recorded; returns those
-- not recorded before.
-- name: FireAbsenceAlerts :many
INSERT INTO absence_alerts (member_id, level, org_id, class_id, account_id)
SELECT (@member_ids::uuid[])[g.i], (@levels::text[])[g.i], @org_id::uuid, @class_id::uuid, (@account_ids::uuid[])[g.i]
FROM generate_subscripts(@member_ids::uuid[], 1) AS g (i)
ON CONFLICT (member_id, level) DO NOTHING
RETURNING member_id, level;

-- The members with a record in a session (a close's evaluation).
-- name: SessionRecordMembers :many
SELECT member_id FROM attendance_records WHERE session_id = @session_id AND org_id = @org_id ORDER BY member_id;

-- The limit turned off: the class's alerts go (a later limit starts afresh).
-- name: DeleteClassAbsenceAlerts :execrows
DELETE FROM absence_alerts WHERE class_id = @class_id AND org_id = @org_id;

-- name: SetClassAbsenceLimit :one
UPDATE classes SET absence_limit = sqlc.narg(absence_limit), updated_at = now()
WHERE id = @id AND org_id = @org_id AND owner_id = @owner_id
RETURNING *;

-- A session's class, locked before the session is closed (the close's
-- evaluation reads its limit): a limit change (FOR NO KEY UPDATE) waits for
-- the close or the close for it, and the sweeper takes the class before the
-- session, as the professor's close does.
-- name: LockSessionClass :one
SELECT c.* FROM classes c
JOIN attendance_sessions s ON s.class_id = c.id AND s.org_id = c.org_id
WHERE s.id = @session_id AND s.org_id = @org_id AND c.org_id = @org_id
FOR SHARE OF c;

-- The student's own count against the class's limit (their attendance
-- read): no row when they are not an active member.
-- name: MyAbsenceCount :one
SELECT c.absence_limit,
       (SELECT count(*) FROM attendance_records r
        JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed'
        WHERE r.member_id = m.id AND r.org_id = m.org_id AND r.status = 'absent')::integer AS absent
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.account_id = @account_id AND m.status = 'active';

-- name: ListAbsenceAlerts :many
SELECT member_id, level, at FROM absence_alerts WHERE class_id = @class_id AND org_id = @org_id ORDER BY member_id, level;
