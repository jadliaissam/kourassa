-- Engagement points (M11-T01a, docs/specs/engagement.md): a class's
-- settings, and each active member's count of every event of the catalogue,
-- derived from the class's records in one statement (nothing stored).

-- A class's settings; no row: the defaults (off, the preset).
-- name: GetClassEngagement :one
SELECT * FROM class_engagement WHERE class_id = @class_id AND org_id = @org_id;

-- The owner's save (the class locked as the actor's own before:
-- classes.Locked; the owner filter here and the restrictive policies again).
-- name: SaveClassEngagement :one
INSERT INTO class_engagement (class_id, org_id, enabled, leaderboard, rules, updated_by, updated_at)
SELECT c.id, c.org_id, @enabled, @leaderboard, @rules, @updated_by, now()
FROM classes c WHERE c.id = @class_id AND c.org_id = @org_id AND c.owner_id = @updated_by
ON CONFLICT (class_id) DO UPDATE SET enabled = EXCLUDED.enabled, leaderboard = EXCLUDED.leaderboard,
  rules = EXCLUDED.rules, updated_by = EXCLUDED.updated_by, updated_at = EXCLUDED.updated_at
RETURNING *;

-- A student's own active membership of the class, with the class's grading
-- config (the pass mark) and its engagement settings (null: no row).
-- name: MyEngagementMembership :one
SELECT m.id AS member_id, c.grading_config, e.enabled AS enabled, e.rules AS rules
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
LEFT JOIN class_engagement e ON e.class_id = c.id AND e.org_id = c.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active';

-- Every active member's count of each event (or one member's, member_id
-- set), in one statement. The rules of each event (docs/specs/engagement.md,
-- "Events"), mirrored by engagement.Count and checked against it:
--   attendance_present / _late  a record present / late (absent, excused: nothing)
--   quiz_submitted              a quiz with at least one submitted attempt
--   quiz_pass                   a quiz whose grades are published with a scored
--                               attempt at or above the pass mark (on 20)
--   lab_on_time                 a lab whose first save is at or before its due
--                               (least of closes_at and closed_at; none: on
--                               time), or the member's reopen, the later one
--   assignment_on_time          an assignment submitted at or before its due
--                               date or the member's extension, the later one
--   material_done               an item marked done
--   participation_plus / _minus a +1 / −1 mark
-- name: EngagementCounts :many
WITH m AS (
  SELECT cm.id FROM class_members cm
  WHERE cm.class_id = @class_id AND cm.org_id = @org_id AND cm.status = 'active'
    AND (sqlc.narg(member_id)::uuid IS NULL OR cm.id = sqlc.narg(member_id)::uuid)
  ORDER BY cm.id
  LIMIT 2000
),
att AS (
  SELECT r.member_id,
         count(*) FILTER (WHERE r.status = 'present') AS present,
         count(*) FILTER (WHERE r.status = 'late') AS late
  FROM attendance_records r JOIN m ON m.id = r.member_id
  WHERE r.class_id = @class_id AND r.org_id = @org_id
  GROUP BY r.member_id
),
pm AS (
  SELECT p.member_id, count(*) FILTER (WHERE p.value = 1) AS plus, count(*) FILTER (WHERE p.value = -1) AS minus
  FROM participation_marks p JOIN m ON m.id = p.member_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id
  GROUP BY p.member_id
),
quiz AS (
  SELECT t.member_id,
         count(DISTINCT t.assessment_id) FILTER (WHERE t.state <> 'in_progress') AS submitted,
         count(DISTINCT t.assessment_id) FILTER (WHERE t.state = 'scored' AND a.grades_published_at IS NOT NULL
           AND tot.total > 0 AND t.score * 20 >= (@pass_mark::float8)::numeric * tot.total) AS passed
  FROM assessments a
  JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id
  JOIN m ON m.id = t.member_id
  LEFT JOIN LATERAL (
    SELECT coalesce(sum(q.points), 0) AS total FROM attempt_questions q
    WHERE q.attempt_id = t.id AND q.org_id = t.org_id AND t.state = 'scored') tot ON true
  WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft'
  GROUP BY t.member_id
),
lab AS (
  SELECT s.member_id, count(*) AS on_time
  FROM (SELECT ls.member_id, ls.lab_id, min(ls.created_at) AS first_at
        FROM lab_submissions ls JOIN m ON m.id = ls.member_id
        WHERE ls.class_id = @class_id AND ls.org_id = @org_id
        GROUP BY ls.member_id, ls.lab_id) s
  JOIN labs l ON l.id = s.lab_id AND l.org_id = @org_id
  LEFT JOIN lab_extensions e ON e.lab_id = s.lab_id AND e.member_id = s.member_id AND e.org_id = @org_id
  WHERE least(l.closes_at, l.closed_at) IS NULL OR s.first_at <= greatest(least(l.closes_at, l.closed_at), e.until)
  GROUP BY s.member_id
),
asg AS (
  SELECT s.member_id, count(*) AS on_time
  FROM assignment_submissions s
  JOIN m ON m.id = s.member_id
  JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id
  LEFT JOIN assignment_extensions e ON e.assessment_id = s.assessment_id AND e.member_id = s.member_id AND e.org_id = s.org_id
  WHERE s.class_id = @class_id AND s.org_id = @org_id
    AND (a.closes_at IS NULL OR s.created_at <= greatest(a.closes_at, e.until))
  GROUP BY s.member_id
),
mat AS (
  SELECT p.member_id, count(*) AS done
  FROM item_progress p JOIN m ON m.id = p.member_id
  WHERE p.class_id = @class_id AND p.org_id = @org_id
  GROUP BY p.member_id
)
SELECT m.id AS member_id,
       coalesce(att.present, 0)::integer AS attendance_present,
       coalesce(att.late, 0)::integer AS attendance_late,
       coalesce(quiz.submitted, 0)::integer AS quiz_submitted,
       coalesce(quiz.passed, 0)::integer AS quiz_pass,
       coalesce(lab.on_time, 0)::integer AS lab_on_time,
       coalesce(asg.on_time, 0)::integer AS assignment_on_time,
       coalesce(mat.done, 0)::integer AS material_done,
       coalesce(pm.plus, 0)::integer AS participation_plus,
       coalesce(pm.minus, 0)::integer AS participation_minus
FROM m
LEFT JOIN att ON att.member_id = m.id
LEFT JOIN pm ON pm.member_id = m.id
LEFT JOIN quiz ON quiz.member_id = m.id
LEFT JOIN lab ON lab.member_id = m.id
LEFT JOIN asg ON asg.member_id = m.id
LEFT JOIN mat ON mat.member_id = m.id
ORDER BY m.id;
