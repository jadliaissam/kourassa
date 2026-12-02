-- The professor's profile of one student of a class (UX4-T05s,
-- docs/specs/student-profile.md). Every query carries the org and the class.

-- The active student: account, status and joining date.
-- name: StudentProfileMember :one
SELECT m.id, m.account_id, m.joined_at, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, a.status AS account_status,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND (m.chat_muted_until IS NULL OR m.chat_muted_until > @now::timestamptz) THEN m.chat_muted_at END) AS muted_at,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND m.chat_muted_until > @now::timestamptz THEN m.chat_muted_until END) AS muted_until,
       EXISTS (SELECT 1 FROM roster_entries e WHERE e.claimed_by = m.id AND e.org_id = m.org_id AND e.class_id = m.class_id AND e.state = 'active')::boolean AS roster_matched,
       EXISTS (SELECT 1 FROM roster_entries e WHERE e.org_id = m.org_id AND e.class_id = m.class_id AND e.state = 'active')::boolean AS has_roster
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- Course progress counts, from the class's assignments (open), normal labs
-- (not drafts) and quizzes (not drafts): how many exist and how many the
-- member has handed in or taken. Each count starts from the class's
-- assessments or labs (assessments_class_idx, labs_class_idx) and reaches
-- the member's records by their keys.
-- name: StudentProfileProgress :one
SELECT
  (SELECT count(*) FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
    WHERE a.class_id = @class_id AND a.org_id = @org_id AND g.state = 'open')::int AS assignments_total,
  (SELECT count(*) FROM assessments a JOIN assignments g ON g.assessment_id = a.id AND g.org_id = a.org_id
    WHERE a.class_id = @class_id AND a.org_id = @org_id AND g.state = 'open'
      AND EXISTS (SELECT 1 FROM assignment_submissions s WHERE s.assessment_id = a.id AND s.member_id = @member_id AND s.org_id = a.org_id))::int AS assignments_done,
  (SELECT count(*) FROM labs l WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.kind = 'normal' AND l.state <> 'draft')::int AS labs_total,
  (SELECT count(*) FROM labs l WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.kind = 'normal' AND l.state <> 'draft'
      AND EXISTS (SELECT 1 FROM lab_submissions s WHERE s.lab_id = l.id AND s.member_id = @member_id AND s.org_id = l.org_id))::int AS labs_done,
  (SELECT count(*) FROM assessments a WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft')::int AS quizzes_total,
  (SELECT count(*) FROM assessments a WHERE a.class_id = @class_id AND a.org_id = @org_id AND a.kind = 'quiz' AND a.state <> 'draft'
      AND EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id AND t.member_id = @member_id AND t.org_id = a.org_id AND t.state <> 'in_progress'))::int AS quizzes_done;

-- The member's latest events in the class, newest first, at most lim (each
-- branch takes its own newest lim rows through the member's keys). When
-- only_active is true, an attendance record counts only when present or late
-- (the at-risk rule's "activity"): used with lim 1 for the last activity.
-- The attendance branch starts from the member's records (attendance_records_member_idx)
-- and takes the class from the session: a class predicate on the record would let
-- a generic plan walk the class's records instead (the member belongs to one class).
-- name: StudentProfileActivity :many
SELECT x.kind, x.title, x.at, x.detail, x.ref_id FROM (
  (SELECT 'attendance'::text AS kind, ''::text AS title, coalesce(s.opened_at, s.ends_at)::timestamptz AS at, r.status::text AS detail, s.id AS ref_id
   FROM attendance_records r
   JOIN attendance_sessions s ON s.id = r.session_id AND s.org_id = r.org_id AND s.status = 'closed'
   WHERE r.member_id = @member_id AND r.org_id = @org_id AND s.class_id = @class_id
     AND (NOT @only_active::boolean OR r.status IN ('present', 'late'))
   ORDER BY coalesce(s.opened_at, s.ends_at) DESC LIMIT @lim::int)
  UNION ALL
  (SELECT 'material'::text, i.title, p.done_at::timestamptz, ''::text, i.id
   FROM item_progress p JOIN course_items i ON i.id = p.item_id AND i.owner_id = @owner_id
   WHERE p.member_id = @member_id AND p.org_id = @org_id AND p.class_id = @class_id
   ORDER BY p.done_at DESC LIMIT @lim::int)
  UNION ALL
  (SELECT 'lab'::text, l.title, max(greatest(s.created_at, s.updated_at))::timestamptz, ''::text, l.id
   FROM labs l JOIN lab_submissions s ON s.lab_id = l.id AND s.org_id = l.org_id AND s.member_id = @member_id
   WHERE l.class_id = @class_id AND l.org_id = @org_id
   GROUP BY l.id, l.title
   ORDER BY max(greatest(s.created_at, s.updated_at)) DESC LIMIT @lim::int)
  UNION ALL
  (SELECT 'assignment'::text, a.title, greatest(s.created_at, s.updated_at)::timestamptz, ''::text, a.id
   FROM assessments a JOIN assignment_submissions s ON s.assessment_id = a.id AND s.org_id = a.org_id AND s.member_id = @member_id
   WHERE a.class_id = @class_id AND a.org_id = @org_id
   ORDER BY greatest(s.created_at, s.updated_at) DESC LIMIT @lim::int)
  UNION ALL
  (SELECT 'quiz'::text, a.title, greatest(t.started_at, t.submitted_at)::timestamptz, t.state::text, a.id
   FROM assessments a JOIN attempts t ON t.assessment_id = a.id AND t.org_id = a.org_id AND t.member_id = @member_id
   WHERE a.class_id = @class_id AND a.org_id = @org_id
   ORDER BY greatest(t.started_at, t.submitted_at) DESC LIMIT @lim::int)
  UNION ALL
  (SELECT 'message'::text, ''::text, m.created_at::timestamptz, ''::text, m.id
   FROM chat_messages m
   WHERE m.sender_id = @account_id AND m.org_id = @org_id AND m.deleted_at IS NULL
     AND m.channel_id = (SELECT ch.id FROM chat_channels ch WHERE ch.class_id = @class_id AND ch.org_id = @org_id AND ch.kind = 'class')
   ORDER BY m.created_at DESC LIMIT @lim::int)
) x
ORDER BY x.at DESC, x.kind, x.ref_id
LIMIT @lim::int;

-- The class channel (no row until the class chat was first turned on).
-- name: StudentProfileClassChannel :one
SELECT ch.id FROM chat_channels ch WHERE ch.class_id = @class_id AND ch.org_id = @org_id AND ch.kind = 'class';

-- The student's last live message in the class channel (chat_messages_author_idx).
-- name: StudentProfileLastMessage :one
SELECT max(m.created_at) AS at FROM chat_messages m
WHERE m.sender_id = @account_id AND m.channel_id = @channel_id AND m.org_id = @org_id AND m.deleted_at IS NULL;

-- The student's last reminder from their profile (student_reminders_member_idx;
-- an assignment's reminder, UX9-T01s, has its own rule); the member is the
-- class's, checked by the caller.
-- name: StudentReminderLast :one
SELECT max(sent_at) AS at FROM student_reminders
WHERE member_id = @member_id AND class_id = @class_id AND org_id = @org_id AND assessment_id IS NULL;

-- name: StudentReminderInsert :exec
INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at) VALUES (@id, @org_id, @class_id, @member_id, @sent_by, @sent_at::timestamptz);

-- The professor's reminders since a time (student_reminders_sender_idx).
-- name: StudentReminderCountSince :one
SELECT count(*)::int FROM student_reminders WHERE sent_by = @sent_by AND org_id = @org_id AND sent_at >= @since::timestamptz;
