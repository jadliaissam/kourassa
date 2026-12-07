-- The calendar (M7-T05a, docs/specs/calendar.md): a person's dates over a
-- bounded window [from_at, to_at), one query per item kind over all their
-- active classes (a class not archived, in an org not archived). A student:
-- the classes they are an active member of, with their own extensions only;
-- a professor: the classes they own in the active org, the plain windows.
-- An item is listed when it overlaps the window: a window [start, end) when
-- start < to_at and end > from_at; a point (a due date) when it falls in it.

-- Quizzes out of draft, the student's own extension added to the close.
-- name: StudentCalendarQuizzes :many
SELECT a.id, a.title, c.id AS class_id, c.title AS class_title, o.timezone,
       a.opens_at::timestamptz AS starts_at,
       (a.closes_at + make_interval(secs => coalesce(e.extension_s, 0)))::timestamptz AS ends_at,
       (e.extension_s IS NOT NULL)::boolean AS extended
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN assessments a ON a.class_id = m.class_id AND a.org_id = m.org_id AND a.kind = 'quiz' AND a.state <> 'draft'
LEFT JOIN assessment_extensions e ON e.assessment_id = a.id AND e.org_id = a.org_id AND e.member_id = m.id
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND a.opens_at < @to_at::timestamptz
  AND a.closes_at + make_interval(secs => coalesce(e.extension_s, 0)) > @from_at::timestamptz
ORDER BY a.opens_at, a.id
LIMIT 1000;

-- name: ProfessorCalendarQuizzes :many
SELECT a.id, a.title, c.id AS class_id, c.title AS class_title, o.timezone,
       a.opens_at::timestamptz AS starts_at, a.closes_at::timestamptz AS ends_at
FROM classes c
JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
JOIN assessments a ON a.class_id = c.id AND a.org_id = c.org_id AND a.kind = 'quiz' AND a.state <> 'draft'
WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
  AND a.opens_at < @to_at::timestamptz AND a.closes_at > @from_at::timestamptz
ORDER BY a.opens_at, a.id
LIMIT 1000;

-- Open assignments (out of draft) with a due date; a student sees one once
-- its opening has passed (as the class page), at their own extension's
-- date when it is later than the due date.
-- name: StudentCalendarAssignments :many
SELECT a.id, a.title, c.id AS class_id, c.title AS class_title, o.timezone,
       greatest(a.closes_at, e.until)::timestamptz AS due_at,
       (e.until IS NOT NULL AND e.until > a.closes_at)::boolean AS extended
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN assignments s ON s.class_id = m.class_id AND s.org_id = m.org_id AND s.state = 'open'
  AND (s.opens_at IS NULL OR s.opens_at <= @now::timestamptz)
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id AND a.closes_at IS NOT NULL
LEFT JOIN assignment_extensions e ON e.assessment_id = s.assessment_id AND e.org_id = s.org_id AND e.member_id = m.id
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND greatest(a.closes_at, e.until) >= @from_at::timestamptz AND greatest(a.closes_at, e.until) < @to_at::timestamptz
ORDER BY 6, a.id
LIMIT 1000;

-- name: ProfessorCalendarAssignments :many
SELECT a.id, a.title, c.id AS class_id, c.title AS class_title, o.timezone, a.closes_at::timestamptz AS due_at
FROM classes c
JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
JOIN assignments s ON s.class_id = c.id AND s.org_id = c.org_id AND s.state = 'open'
JOIN assessments a ON a.id = s.assessment_id AND a.org_id = s.org_id AND a.closes_at IS NOT NULL
WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
  AND a.closes_at >= @from_at::timestamptz AND a.closes_at < @to_at::timestamptz
ORDER BY a.closes_at, a.id
LIMIT 1000;

-- Normal labs out of draft with a date (a live lab has none: its session is
-- listed). A lab's close (b.close_at) is its due date while open; once
-- closed, its close (closed_at) or its due date if earlier (the gradebook's
-- labDue: a lab closed early by hand keeps closes_at). A student sees one
-- once its opening has passed (as the class page), and its close is their
-- own reopen's end when that is later (M4-T06). The filter is here, the item
-- in calendar.labClose (the same rule).
-- name: StudentCalendarLabs :many
SELECT l.id, l.title, c.id AS class_id, c.title AS class_title, o.timezone,
       l.state, l.opens_at, l.closes_at, l.closed_at, x.until AS extension_until
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN labs l ON l.class_id = m.class_id AND l.org_id = m.org_id AND l.kind = 'normal' AND l.state <> 'draft'
  AND (l.opens_at IS NULL OR l.opens_at <= @now::timestamptz)
LEFT JOIN lab_extensions x ON x.lab_id = l.id AND x.org_id = l.org_id AND x.member_id = m.id
CROSS JOIN LATERAL (SELECT CASE WHEN l.state = 'closed' THEN least(l.closes_at, l.closed_at) ELSE l.closes_at END AS close_at) b
CROSS JOIN LATERAL (SELECT CASE WHEN x.until IS NOT NULL AND b.close_at IS NOT NULL AND x.until > b.close_at
                               THEN x.until ELSE b.close_at END AS close_at) z
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND coalesce(l.opens_at, z.close_at) < @to_at::timestamptz
  AND (CASE WHEN l.opens_at IS NOT NULL AND z.close_at IS NOT NULL THEN z.close_at > @from_at::timestamptz
            ELSE coalesce(l.opens_at, z.close_at) >= @from_at::timestamptz END)
ORDER BY coalesce(l.opens_at, z.close_at), l.id
LIMIT 1000;

-- name: ProfessorCalendarLabs :many
SELECT l.id, l.title, c.id AS class_id, c.title AS class_title, o.timezone,
       l.state, l.opens_at, l.closes_at, l.closed_at
FROM classes c
JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
JOIN labs l ON l.class_id = c.id AND l.org_id = c.org_id AND l.kind = 'normal' AND l.state <> 'draft'
CROSS JOIN LATERAL (SELECT CASE WHEN l.state = 'closed' THEN least(l.closes_at, l.closed_at) ELSE l.closes_at END AS close_at) z
WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
  AND coalesce(l.opens_at, z.close_at) < @to_at::timestamptz
  AND (CASE WHEN l.opens_at IS NOT NULL AND z.close_at IS NOT NULL THEN z.close_at > @from_at::timestamptz
            ELSE coalesce(l.opens_at, z.close_at) >= @from_at::timestamptz END)
ORDER BY coalesce(l.opens_at, z.close_at), l.id
LIMIT 1000;

-- Attendance sessions planned or open: from their opening (or the planned
-- time) to ends_at. A student sees the whole class's and their own groups'.
-- name: StudentCalendarSessions :many
SELECT s.id, s.status, c.id AS class_id, c.title AS class_title, o.timezone,
       coalesce(s.opened_at, s.planned_for)::timestamptz AS starts_at, s.ends_at,
       g.id AS group_id, g.kind AS group_kind, g.name AS group_name
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN attendance_sessions s ON s.class_id = m.class_id AND s.org_id = m.org_id AND s.status IN ('planned', 'open')
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND (s.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))
  AND coalesce(s.opened_at, s.planned_for) < @to_at::timestamptz AND s.ends_at > @from_at::timestamptz
ORDER BY 6, s.id
LIMIT 1000;

-- name: ProfessorCalendarSessions :many
SELECT s.id, s.status, c.id AS class_id, c.title AS class_title, o.timezone,
       coalesce(s.opened_at, s.planned_for)::timestamptz AS starts_at, s.ends_at,
       g.id AS group_id, g.kind AS group_kind, g.name AS group_name
FROM classes c
JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
JOIN attendance_sessions s ON s.class_id = c.id AND s.org_id = c.org_id AND s.status IN ('planned', 'open')
LEFT JOIN class_groups g ON g.id = s.group_id AND g.org_id = s.org_id
WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
  AND coalesce(s.opened_at, s.planned_for) < @to_at::timestamptz AND s.ends_at > @from_at::timestamptz
ORDER BY 6, s.id
LIMIT 1000;

-- Office hours (UX12-T02s): the rows whose dates may fall in the window
-- (a day's margin on each side for the zone); calendar.occurrences expands
-- a weekly series and keeps the occurrences overlapping the window. A
-- student sees those shown to a class they are an active member of (the
-- class still the office hour's owner's), with those classes only.
-- name: StudentCalendarOfficeHours :many
SELECT h.id, h.room, h.first_on, h.start_minute, h.end_minute, h.weekly, h.until_on, o.timezone,
       array_agg(c.id ORDER BY c.title, c.id)::uuid[] AS class_ids,
       array_agg(c.title ORDER BY c.title, c.id)::text[] AS class_titles
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN office_hour_classes hc ON hc.class_id = c.id AND hc.org_id = c.org_id
JOIN office_hours h ON h.id = hc.office_hour_id AND h.org_id = hc.org_id AND h.owner_id = c.owner_id
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND h.first_on <= (sqlc.arg(to_at)::timestamptz AT TIME ZONE o.timezone)::date + 1
  AND coalesce(CASE WHEN h.weekly THEN h.until_on ELSE h.first_on END, 'infinity'::date) >= (sqlc.arg(from_at)::timestamptz AT TIME ZONE o.timezone)::date - 1
GROUP BY h.id, o.id
ORDER BY h.first_on, h.id
LIMIT 1000;

-- A professor sees their own, with the classes they are shown to (theirs,
-- not archived).
-- name: ProfessorCalendarOfficeHours :many
SELECT h.id, h.room, h.first_on, h.start_minute, h.end_minute, h.weekly, h.until_on, o.timezone, x.class_ids, x.class_titles
FROM office_hours h
JOIN orgs o ON o.id = h.org_id AND o.archived_at IS NULL
CROSS JOIN LATERAL (
  SELECT coalesce(array_agg(c.id ORDER BY c.title, c.id), '{}')::uuid[] AS class_ids,
         coalesce(array_agg(c.title ORDER BY c.title, c.id), '{}')::text[] AS class_titles
  FROM office_hour_classes hc
  JOIN classes c ON c.id = hc.class_id AND c.org_id = hc.org_id AND c.owner_id = h.owner_id AND c.archived_at IS NULL
  WHERE hc.office_hour_id = h.id AND hc.org_id = h.org_id
) x
WHERE h.org_id = @org_id AND h.owner_id = @account_id
  AND h.first_on <= (sqlc.arg(to_at)::timestamptz AT TIME ZONE o.timezone)::date + 1
  AND coalesce(CASE WHEN h.weekly THEN h.until_on ELSE h.first_on END, 'infinity'::date) >= (sqlc.arg(from_at)::timestamptz AT TIME ZONE o.timezone)::date - 1
ORDER BY h.first_on, h.id
LIMIT 1000;

-- Presentations (PR-T01s) with a date, not cancelled or excused: a student's
-- own (an active assignee), a professor's classes'. An item overlaps the
-- window: from its date to its end (date + duration), a point without a
-- duration. Duration at most 600 minutes: the professor's read uses
-- presentations_class_idx from scan_from, 10 hours before the window.
-- name: StudentCalendarPresentations :many
SELECT p.id, p.title, p.scheduled_at::timestamptz AS starts_at, p.duration_minutes, p.room, p.status,
       c.id AS class_id, c.title AS class_title, o.timezone
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id AND c.archived_at IS NULL
JOIN orgs o ON o.id = m.org_id AND o.archived_at IS NULL
JOIN presentation_assignees pa ON pa.member_id = m.id AND pa.org_id = m.org_id
JOIN presentations p ON p.id = pa.presentation_id AND p.org_id = pa.org_id
  AND p.scheduled_at IS NOT NULL AND p.status NOT IN ('cancelled', 'excused')
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status = 'active'
  AND p.scheduled_at < @to_at::timestamptz
  AND (p.scheduled_at >= @from_at::timestamptz OR p.scheduled_at + p.duration_minutes * interval '1 minute' > @from_at::timestamptz)
ORDER BY p.scheduled_at, p.id
LIMIT 1000;

-- name: ProfessorCalendarPresentations :many
SELECT p.id, p.title, p.scheduled_at::timestamptz AS starts_at, p.duration_minutes, p.room, p.status,
       c.id AS class_id, c.title AS class_title, o.timezone
FROM classes c
JOIN orgs o ON o.id = c.org_id AND o.archived_at IS NULL
JOIN presentations p ON p.class_id = c.id AND p.org_id = c.org_id
WHERE c.org_id = @org_id AND c.owner_id = @account_id AND c.archived_at IS NULL
  AND p.scheduled_at IS NOT NULL AND p.status NOT IN ('cancelled', 'excused')
  AND p.scheduled_at >= @scan_from::timestamptz AND p.scheduled_at < @to_at::timestamptz
  AND (p.scheduled_at >= @from_at::timestamptz OR p.scheduled_at + p.duration_minutes * interval '1 minute' > @from_at::timestamptz)
ORDER BY p.scheduled_at, p.id
LIMIT 1000;
