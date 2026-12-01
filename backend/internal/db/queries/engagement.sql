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
--   (optin_only true: the leaderboard's members only, opted in with an
--   active account, M11-T02a.)
WITH m AS (
  SELECT cm.id, cm.leaderboard_optin FROM class_members cm
  WHERE cm.class_id = @class_id AND cm.org_id = @org_id AND cm.status = 'active'
    AND (sqlc.narg(member_id)::uuid IS NULL OR cm.id = sqlc.narg(member_id)::uuid)
    AND (sqlc.narg(optin_only)::boolean IS NOT TRUE
      OR (cm.leaderboard_optin AND EXISTS (SELECT 1 FROM accounts a WHERE a.id = cm.account_id AND a.org_id = cm.org_id AND a.status = 'active')))
  ORDER BY cm.id
  LIMIT 2000
),
att AS (
  SELECT r.member_id,
         count(*) FILTER (WHERE r.status = 'present') AS present,
         count(*) FILTER (WHERE r.status = 'late') AS late
  FROM attendance_records r JOIN m ON m.id = r.member_id
  WHERE r.class_id = @class_id AND r.org_id = @org_id
    -- A cancelled session's records count nowhere (H-T01s).
    AND NOT EXISTS (SELECT 1 FROM attendance_sessions s WHERE s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'cancelled')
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
SELECT m.id AS member_id, m.leaderboard_optin,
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

-- Badges and the leaderboard (M11-T02a, docs/specs/engagement.md "Badges",
-- "Leaderboard").

-- The classes the badge sweep visits (SECURITY DEFINER, ids only).
-- name: EngagementSweepClasses :many
SELECT d.class_id::uuid AS class_id, d.org_id::uuid AS org_id
FROM app_engagement_classes(@lim::integer) AS d (class_id, org_id);

-- The class's title when engagement is still on (the sweep's re-check).
-- name: BadgeSweepClass :one
SELECT c.title FROM classes c
JOIN class_engagement e ON e.class_id = c.id AND e.org_id = c.org_id AND e.enabled
WHERE c.id = @class_id AND c.org_id = @org_id;

-- The members the sweep may award: active memberships of active accounts
-- (never a pending, removed or "former" member).
-- name: BadgeMembers :many
SELECT m.id, m.account_id, m.joined_at FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ORDER BY m.id
LIMIT 2000;

-- Every badge held in the class (the sweep skips them; the professor reads them).
-- name: ClassBadges :many
SELECT member_id, badge, earned_at FROM member_badges
WHERE class_id = @class_id AND org_id = @org_id
ORDER BY member_id, earned_at, badge;

-- A member's own badges, earliest first.
-- name: MemberBadges :many
SELECT badge, earned_at FROM member_badges
WHERE member_id = @member_id AND class_id = @class_id AND org_id = @org_id
ORDER BY earned_at, badge;

-- The class's attendance records with their session's time and state; a
-- cancelled session's are left out (H-T01s).
-- name: BadgeSessions :many
SELECT r.member_id, r.session_id, coalesce(s.opened_at, s.ends_at)::timestamptz AS at,
       (s.status = 'closed')::boolean AS closed, r.status
FROM attendance_records r
JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id
WHERE r.class_id = @class_id AND r.org_id = @org_id AND s.class_id = @class_id AND s.status <> 'cancelled';

-- Scored attempts at the class's quizzes (not drafts), each with its own total.
-- name: BadgeAttempts :many
SELECT t.member_id, t.assessment_id AS quiz_id, t.score::float8 AS score,
       coalesce((SELECT sum(q.points) FROM attempt_questions q WHERE q.attempt_id = t.id AND q.org_id = t.org_id), 0)::float8 AS total,
       (a.grades_published_at IS NOT NULL)::boolean AS published
FROM attempts t
JOIN assessments a ON a.id = t.assessment_id AND a.org_id = t.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft'
  AND t.state = 'scored' AND t.score IS NOT NULL;

-- The class's works with a deadline: normal labs (not drafts; the earlier of
-- the due date and the close) and open assignments (their due date). Live
-- labs (a session's, often one group's) are left out.
-- name: BadgeWorks :many
SELECT l.id AS work_id, least(l.closes_at, l.closed_at)::timestamptz AS due, true AS lab
FROM labs l
WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.kind = 'normal' AND l.state <> 'draft'
  AND least(l.closes_at, l.closed_at) IS NOT NULL
UNION ALL
SELECT a.id, a.closes_at::timestamptz, false
FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
WHERE a.class_id = @class_id AND a.org_id = @org_id AND g.state = 'open' AND a.closes_at IS NOT NULL;

-- The members' reopens and extensions of the class's labs and assignments.
-- name: BadgeExtensions :many
SELECT e.lab_id AS work_id, e.member_id, e.until FROM lab_extensions e
WHERE e.class_id = @class_id AND e.org_id = @org_id
UNION ALL
SELECT e.assessment_id, e.member_id, e.until FROM assignment_extensions e
WHERE e.class_id = @class_id AND e.org_id = @org_id;

-- Each member's first save of each lab and assignment of the class.
-- name: BadgeFirstSaves :many
SELECT s.lab_id AS work_id, s.member_id, min(s.created_at)::timestamptz AS first_at FROM lab_submissions s
WHERE s.class_id = @class_id AND s.org_id = @org_id
GROUP BY s.lab_id, s.member_id
UNION ALL
SELECT s.assessment_id, s.member_id, min(s.created_at)::timestamptz FROM assignment_submissions s
WHERE s.class_id = @class_id AND s.org_id = @org_id
GROUP BY s.assessment_id, s.member_id;

-- The class's +1 marks (one row per mark).
-- name: BadgePlusMarks :many
SELECT p.member_id FROM participation_marks p
WHERE p.class_id = @class_id AND p.org_id = @org_id AND p.value = 1;

-- Each active member's visible sections with their items and done counts
-- (SECURITY DEFINER; the sweep's scope only).
-- name: BadgeSections :many
SELECT d.member_id::uuid AS member_id, d.section_id::uuid AS section_id, d.items::integer AS items, d.done::integer AS done
FROM app_engagement_sections(@class_id::uuid, @org_id::uuid, @now::timestamptz) AS d (member_id, section_id, items, done);

-- Awards a member's newly earned badges, once: only an active membership of
-- an active account in a class with engagement on; a badge held already is
-- skipped (ON CONFLICT DO NOTHING). Returns the badges written now.
-- name: AwardBadges :many
INSERT INTO member_badges (member_id, class_id, org_id, badge, earned_at)
SELECT m.id, m.class_id, m.org_id, b.badge, @now::timestamptz
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
JOIN class_engagement e ON e.class_id = m.class_id AND e.org_id = m.org_id AND e.enabled
CROSS JOIN unnest(@badges::text[]) AS b (badge)
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active'
ON CONFLICT (member_id, badge) DO NOTHING
RETURNING badge;

-- The professor's removal of a member's badge (the class locked as the
-- actor's own before; the restrictive policy admits the owner only).
-- Returns the member's account for the student's event.
-- name: DeleteMemberBadge :one
WITH d AS (
  DELETE FROM member_badges b
  WHERE b.member_id = @member_id AND b.class_id = @class_id AND b.org_id = @org_id AND b.badge = @badge
  RETURNING b.member_id, b.org_id, b.earned_at)
SELECT m.account_id, d.earned_at FROM d JOIN class_members m ON m.id = d.member_id AND m.org_id = d.org_id;

-- A student's own active membership with the class's switches, rules, pass
-- mark and whether it accepts changes (null switches: no row).
-- name: MyLeaderboardMembership :one
SELECT m.id AS member_id, m.leaderboard_optin, c.grading_config, c.archived_at AS class_archived_at,
       o.archived_at AS org_archived_at, ow.status AS owner_status,
       e.enabled AS enabled, e.leaderboard AS leaderboard, e.rules AS rules
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN orgs o ON o.id = c.org_id
JOIN accounts ow ON ow.id = c.owner_id
LEFT JOIN class_engagement e ON e.class_id = c.id AND e.org_id = c.org_id
WHERE m.class_id = @class_id AND m.org_id = @org_id AND c.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active';

-- The student's own opt-in (the trigger keeps it the student's).
-- name: SetLeaderboardOptin :execrows
UPDATE class_members SET leaderboard_optin = @optin, updated_at = now()
WHERE id = @member_id AND org_id = @org_id AND account_id = @account_id AND status = 'active';

-- The leaderboard's names: opted-in active members of active accounts.
-- name: LeaderboardNames :many
SELECT m.id AS member_id, app_name(a.display_name, a.display_name_ar) AS display_name FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id AND a.status = 'active'
WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active' AND m.leaderboard_optin
ORDER BY m.id
LIMIT 2000;
