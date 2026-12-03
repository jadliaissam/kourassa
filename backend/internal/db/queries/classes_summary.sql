-- The professor's classes summary (UX12-T03s, docs/specs/classes.md
-- "Classes summary"): the Classes list's figures for all of the owner's
-- classes in the active org at once, a fixed number of statements whatever
-- the number of classes. Each per-class figure reads the class's own rows by
-- its keys (as the class overview does); only active (non-archived) classes
-- get figures, the 200 newest.

-- The owner's classes in the org: active and archived counts, the distinct
-- active students of the active classes (a student in two classes counts
-- once).
-- name: ClassesSummaryTotals :one
SELECT
  (SELECT count(*) FROM classes c WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL)::int AS active_classes,
  (SELECT count(*) FROM classes c WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NOT NULL)::int AS archived_classes,
  (SELECT count(DISTINCT m.account_id) FROM classes c
     JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.status = 'active'
   WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL)::int AS students;

-- The semesters of the owner's classes (the semester filter and the KPI's
-- label), with how many active and archived classes each has.
-- name: ClassesSummarySemesters :many
SELECT s.id, s.label, y.label AS year_label, s.starts_on,
       count(*) FILTER (WHERE c.archived_at IS NULL)::int AS active,
       count(*) FILTER (WHERE c.archived_at IS NOT NULL)::int AS archived
FROM classes c
JOIN semesters s ON s.id = c.semester_id AND s.org_id = c.org_id
JOIN academic_years y ON y.id = s.year_id AND y.org_id = s.org_id
WHERE c.org_id = @org_id AND c.owner_id = @owner_id
GROUP BY s.id, s.label, y.label, s.starts_on
ORDER BY s.starts_on DESC, s.id
LIMIT 100;

-- Per active class: active students, pending requests, copies to grade (the
-- gradebook's cells, grading.LoadBook: a submitted assignment cell with no
-- grade and no override; a published quiz cell whose student has an attempt
-- waiting for an essay or code grade, no scored attempt and no override;
-- active students only), and the week's sessions (not cancelled, starting in
-- [week_start, week_end)) with those still to come (open, or planned and not
-- ended at now).
-- name: ClassesSummaryCounts :many
WITH cls AS (
  SELECT c.id, c.org_id, c.created_at FROM classes c
  WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL
  ORDER BY c.created_at DESC, c.id DESC
  LIMIT 200)
SELECT cls.id,
  (SELECT count(*) FROM class_members m WHERE m.class_id = cls.id AND m.org_id = cls.org_id AND m.status = 'active')::int AS students,
  (SELECT count(*) FROM class_members m WHERE m.class_id = cls.id AND m.org_id = cls.org_id AND m.status = 'pending')::int AS pending_requests,
  ((SELECT count(*) FROM assessments a
      JOIN assignment_submissions x ON x.assessment_id = a.id AND x.org_id = a.org_id
      JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id AND m.status = 'active'
    WHERE a.class_id = cls.id AND a.org_id = cls.org_id AND a.kind = 'manual'
      AND NOT EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = x.assessment_id AND g.member_id = x.member_id)
      AND NOT EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = x.assessment_id AND o.member_id = x.member_id))
   + (SELECT count(*) FROM (
        SELECT 1 FROM assessments a
        JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id
        JOIN class_members m ON m.id = t.member_id AND m.org_id = t.org_id AND m.status = 'active'
        WHERE a.class_id = cls.id AND a.org_id = cls.org_id AND a.kind = 'quiz' AND a.state <> 'draft'
          AND NOT EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = t.assessment_id AND o.member_id = t.member_id)
        GROUP BY t.assessment_id, t.member_id
        HAVING bool_or(t.state = 'grading') AND NOT bool_or(t.state = 'scored')) w))::int AS to_grade,
  (SELECT count(*) FROM attendance_sessions s
   WHERE s.class_id = cls.id AND s.org_id = cls.org_id AND s.status <> 'cancelled'
     AND coalesce(s.opened_at, s.planned_for) >= @week_start::timestamptz
     AND coalesce(s.opened_at, s.planned_for) < @week_end::timestamptz)::int AS week_sessions,
  (SELECT count(*) FROM attendance_sessions s
   WHERE s.class_id = cls.id AND s.org_id = cls.org_id
     AND (s.status = 'open' OR (s.status = 'planned' AND s.ends_at > @now::timestamptz))
     AND coalesce(s.opened_at, s.planned_for) >= @week_start::timestamptz
     AND coalesce(s.opened_at, s.planned_for) < @week_end::timestamptz)::int AS week_remaining
FROM cls
ORDER BY cls.created_at DESC, cls.id DESC;

-- Per active class, at most two rows: 'today', the latest session of the day
-- (org zone, [day_start, now]) that has started, not cancelled; 'next', the
-- class overview's next session (the open one, else the earliest planned one
-- not ended at now). room: the generated session's timetable slot's.
-- name: ClassesSummarySessions :many
WITH cls AS (
  SELECT c.id, c.org_id FROM classes c
  WHERE c.org_id = @org_id AND c.owner_id = @owner_id AND c.archived_at IS NULL
  ORDER BY c.created_at DESC, c.id DESC
  LIMIT 200)
SELECT cls.id AS class_id, 'today'::text AS part, d.id, d.status, d.starts_at, d.ends_at, d.room
FROM cls
CROSS JOIN LATERAL (
  SELECT s.id, s.status, coalesce(s.opened_at, s.planned_for)::timestamptz AS starts_at, s.ends_at, coalesce(t.room, '')::text AS room
  FROM attendance_sessions s
  LEFT JOIN timetable_slots t ON t.id = s.slot_id AND t.org_id = s.org_id
  WHERE s.class_id = cls.id AND s.org_id = cls.org_id AND s.status <> 'cancelled'
    AND coalesce(s.opened_at, s.planned_for) >= @day_start::timestamptz
    AND coalesce(s.opened_at, s.planned_for) <= @now::timestamptz
  ORDER BY coalesce(s.opened_at, s.planned_for) DESC, s.id DESC
  LIMIT 1) d
UNION ALL
SELECT cls.id AS class_id, 'next'::text AS part, n.id, n.status, n.starts_at, n.ends_at, n.room
FROM cls
CROSS JOIN LATERAL (
  SELECT s.id, s.status, coalesce(s.opened_at, s.planned_for)::timestamptz AS starts_at, s.ends_at, coalesce(t.room, '')::text AS room
  FROM attendance_sessions s
  LEFT JOIN timetable_slots t ON t.id = s.slot_id AND t.org_id = s.org_id
  WHERE s.class_id = cls.id AND s.org_id = cls.org_id
    AND (s.status = 'open' OR (s.status = 'planned' AND s.ends_at > @now::timestamptz))
  ORDER BY s.status = 'planned', coalesce(s.opened_at, s.planned_for), s.id
  LIMIT 1) n;
