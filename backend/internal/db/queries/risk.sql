-- At-risk flags (M11-T03a, docs/specs/early-warning.md): a class's rules,
-- the rows the rules read, and the professor's snoozes. Every query runs in
-- the class owner's scope (the restrictive policies admit no one else).

-- A class's risk settings; no row: the defaults (on, the default rules).
-- name: GetClassRisk :one
SELECT * FROM class_risk WHERE class_id = @class_id AND org_id = @org_id;

-- The owner's save (the class locked as the actor's own before:
-- classes.Locked; the owner filter here and the restrictive policies again).
-- name: SaveClassRisk :one
INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by, updated_at)
SELECT c.id, c.org_id, @enabled, @rules, @updated_by, now()
FROM classes c WHERE c.id = @class_id AND c.org_id = @org_id AND c.owner_id = @updated_by
ON CONFLICT (class_id) DO UPDATE SET enabled = EXCLUDED.enabled, rules = EXCLUDED.rules,
  updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
RETURNING *;

-- The members the rules evaluate: active memberships of active accounts
-- (never a pending, removed or "former" member). The first 2000 by name, as
-- the gradebook's and the students list's own cap (UX4-T01s): the same
-- students are read by all three.
-- name: RiskMembers :many
SELECT m.id, m.joined_at FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT 2000;

-- The class's attendance records in closed sessions, with the session's
-- time. Through the class's sessions (attendance_sessions_class_idx, then
-- the records' key): attendance_records has no class index.
-- name: RiskAttendance :many
SELECT r.member_id, r.session_id, coalesce(s.opened_at, s.ends_at)::timestamptz AS at, r.status
FROM attendance_sessions s
JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id AND r.class_id = s.class_id
WHERE s.class_id = @class_id AND s.org_id = @org_id AND s.status = 'closed';

-- The class's works with a deadline: normal labs (not drafts; the earlier of
-- the due date and the close) and open assignments (their due date). Live
-- labs are left out.
-- name: RiskWorks :many
SELECT l.id AS work_id, l.title, least(l.closes_at, l.closed_at)::timestamptz AS due, true AS lab
FROM labs l
WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.kind = 'normal' AND l.state <> 'draft'
  AND least(l.closes_at, l.closed_at) IS NOT NULL
UNION ALL
SELECT a.id, a.title, a.closes_at::timestamptz, false
FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND g.state = 'open' AND a.closes_at IS NOT NULL;

-- Each member's last activity in the class: an attendance record present or
-- late (its session's time), a lab or assignment save, a quiz attempt
-- (started or submitted) and an item marked done. A member without any has
-- no row. Each branch starts from the class's indexed rows (sessions, labs,
-- assessments, item_progress_class_idx) and reaches the records by their
-- keys: the record tables have no class index.
-- name: RiskActivity :many
SELECT x.member_id, max(x.at)::timestamptz AS last_at FROM (
  SELECT r.member_id, coalesce(s.opened_at, s.ends_at) AS at
  FROM attendance_sessions s
  JOIN attendance_records r ON r.session_id = s.id AND r.org_id = s.org_id AND r.class_id = s.class_id
  WHERE s.class_id = @class_id AND s.org_id = @org_id AND r.status IN ('present', 'late') AND s.status <> 'cancelled'
  UNION ALL
  SELECT ls.member_id, greatest(ls.created_at, ls.updated_at)
  FROM labs l JOIN lab_submissions ls ON ls.lab_id = l.id AND ls.org_id = l.org_id AND ls.class_id = l.class_id
  WHERE l.class_id = @class_id AND l.org_id = @org_id
  UNION ALL
  SELECT sb.member_id, greatest(sb.created_at, sb.updated_at)
  FROM assessments a JOIN assignment_submissions sb ON sb.assessment_id = a.id AND sb.org_id = a.org_id AND sb.class_id = a.class_id
  WHERE a.class_id = @class_id AND a.org_id = @org_id
  UNION ALL
  SELECT t.member_id, greatest(t.started_at, t.submitted_at)
  FROM assessments a JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.class_id = a.class_id
  WHERE a.class_id = @class_id AND a.org_id = @org_id
  UNION ALL
  SELECT p.member_id, p.done_at FROM item_progress p
  WHERE p.class_id = @class_id AND p.org_id = @org_id
) x
GROUP BY x.member_id;

-- The works each member saved (any save, a late one too), and the members'
-- reopens and extensions, through the class's labs and assessments and the
-- tables' keys.
-- name: RiskSaves :many
SELECT DISTINCT ls.lab_id AS work_id, ls.member_id
FROM labs l JOIN lab_submissions ls ON ls.lab_id = l.id AND ls.org_id = l.org_id
WHERE l.class_id = @class_id AND l.org_id = @org_id
UNION ALL
SELECT sb.assessment_id, sb.member_id
FROM assessments a JOIN assignment_submissions sb ON sb.assessment_id = a.id AND sb.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id;

-- name: RiskExtensions :many
SELECT e.lab_id AS work_id, e.member_id, e.until
FROM labs l JOIN lab_extensions e ON e.lab_id = l.id AND e.org_id = l.org_id
WHERE l.class_id = @class_id AND l.org_id = @org_id
UNION ALL
SELECT e.assessment_id, e.member_id, e.until
FROM assessments a JOIN assignment_extensions e ON e.assessment_id = a.id AND e.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id;

-- The class's live snoozes (until after now).
-- name: ClassRiskSnoozes :many
SELECT member_id, rule, until, note FROM member_flag_snoozes
WHERE class_id = @class_id AND org_id = @org_id AND until > @now::timestamptz
ORDER BY member_id, rule;

-- The professor's snooze of a member's flag (the class locked as the
-- actor's own before); only an active membership of the class. Replaces a
-- previous snooze of that member and rule.
-- name: SaveRiskSnooze :one
INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, note, snoozed_by, created_at)
SELECT m.id, m.class_id, m.org_id, @rule, @until, sqlc.narg(note), @snoozed_by, now()
FROM class_members m
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ON CONFLICT (member_id, rule) DO UPDATE SET until = EXCLUDED.until, note = EXCLUDED.note,
  snoozed_by = EXCLUDED.snoozed_by, created_at = EXCLUDED.created_at
RETURNING rule, until, note;

-- The professor's lift of a live snooze.
-- name: DeleteRiskSnooze :execrows
DELETE FROM member_flag_snoozes
WHERE member_id = @member_id AND class_id = @class_id AND org_id = @org_id AND rule = @rule AND until > @now::timestamptz;
