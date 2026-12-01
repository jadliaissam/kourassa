-- The join flow (M1-T05): every query names org_id.

-- Locks the class a code opens in the student's org. A statement of its own:
-- the next one (GetJoinClass) takes a fresh snapshot once the lock is held,
-- so it sees a membership written by a join or decision that held it before.
-- name: LockJoinClass :one
SELECT id FROM classes WHERE join_code = upper(@code::text) AND org_id = @org_id
FOR NO KEY UPDATE;

-- The locked class, with what the join checks: the read-only predicate's
-- inputs and the student's membership, if any.
-- name: GetJoinClass :one
SELECT c.id, c.org_id, c.title, c.owner_id, c.join_enabled, c.join_auto_approve, c.archived_at,
       o.archived_at AS org_archived_at, o.timezone AS org_timezone,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       app_name(a.display_name, a.display_name_ar) AS professor_name,
       m.id AS member_id, coalesce(m.status, '')::text AS member_status, m.joined_at AS member_joined_at
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
LEFT JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = @account_id
WHERE c.id = @class_id AND c.org_id = @org_id;

-- A join that made a pending or active membership is one use of the code
-- (UX2-T01s). The class is locked by LockJoinClass in this transaction, so
-- concurrent joins add up; updated_at is the class settings', not touched.
-- name: BumpJoinCodeUses :exec
UPDATE classes SET join_code_uses = join_code_uses + 1 WHERE id = @id AND org_id = @org_id;

-- A student's classes (pending and active), newest first, with their groups;
-- class_id narrows it to one (the student's class page, M1-T06).
-- name: MyClasses :many
SELECT m.id AS member_id, m.status, m.joined_at, c.id AS class_id, c.title, app_name(a.display_name, a.display_name_ar) AS professor_name,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM member_groups mg JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
                 WHERE mg.member_id = m.id AND mg.org_id = m.org_id), '[]')::jsonb AS groups,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at, o.timezone AS org_timezone,
       c.logo_file_id AS class_logo_file_id, c.banner_file_id AS class_banner_file_id,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       -- The quizzes open now for this student (M3-T10), each with its close plus the student's extension.
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', q.id, 'closes_at', q.closes_at + make_interval(secs => coalesce(e.extension_s, 0))) ORDER BY q.closes_at)
                 FROM assessments q
                 LEFT JOIN assessment_extensions e ON e.assessment_id = q.id AND e.org_id = q.org_id AND e.member_id = m.id
                 WHERE q.class_id = m.class_id AND q.org_id = m.org_id AND q.kind = 'quiz' AND m.status = 'active'
                   -- closed by hand too: an extension may run past it.
                   AND q.state IN ('scheduled', 'open', 'closed') AND q.opens_at <= @now::timestamptz
                   AND q.closes_at + make_interval(secs => coalesce(e.extension_s, 0)) > @now::timestamptz), '[]')::jsonb AS open_quizzes,
       -- The labs in progress for this student (M4-T09b): those they see (MyLabs'
       -- rule) that take their answers now: open and before the due date, or
       -- reopened for them (M4-T06) until a later instant. closes_at: when
       -- that ends for them (null: when the professor closes it).
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', l.id, 'closes_at',
                   CASE WHEN x.until IS NOT NULL AND (l.state = 'closed' OR l.closes_at IS NOT NULL AND x.until > l.closes_at) THEN x.until ELSE l.closes_at END)
                   ORDER BY coalesce(CASE WHEN x.until IS NOT NULL AND (l.state = 'closed' OR l.closes_at IS NOT NULL AND x.until > l.closes_at) THEN x.until ELSE l.closes_at END, 'infinity'::timestamptz), l.id)
                 FROM labs l
                 LEFT JOIN lab_extensions x ON x.lab_id = l.id AND x.member_id = m.id AND x.org_id = l.org_id AND x.until > @now::timestamptz
                 WHERE l.class_id = m.class_id AND l.org_id = m.org_id AND m.status = 'active' AND l.state <> 'draft'
                   AND (l.state = 'open' AND (l.closes_at IS NULL OR l.closes_at > @now::timestamptz) OR x.until IS NOT NULL)
                   AND (l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= @now::timestamptz)
                     OR l.kind = 'live' AND EXISTS (
                       SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = l.org_id AND s.opened_at IS NOT NULL
                         AND (s.group_id IS NULL OR EXISTS (SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))))),
                '[]')::jsonb AS open_labs
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
JOIN orgs o ON o.id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = m.org_id AND om.professor_id = c.owner_id
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status IN ('pending', 'active')
  AND (sqlc.narg(class_id)::uuid IS NULL OR c.id = sqlc.narg(class_id)::uuid)
ORDER BY m.joined_at DESC, m.id
LIMIT 200;

-- A pending or rejected request asks again: pending, with a new request date.
-- name: RequestAgain :one
UPDATE class_members SET status = @status, joined_at = now(), updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND status IN ('pending', 'rejected')
RETURNING *;

-- Approves or rejects pending requests of the class, all at once; returns
-- what the emails and events need.
-- name: DecideJoinRequests :many
WITH done AS (
  UPDATE class_members m SET status = @new_status::text, updated_at = now()
  WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.id = ANY(@ids::uuid[]) AND m.status = 'pending'
  RETURNING m.id, m.account_id
)
SELECT done.id, done.account_id, a.email, a.locale, a.status AS account_status
FROM done JOIN accounts a ON a.id = done.account_id AND a.org_id IS NOT NULL; -- the members are the org's students

-- The syllabus of a class's course for the student (M2-T01): the function
-- checks the active membership (SECURITY DEFINER, migration 00034).
-- name: ClassSyllabus :one
SELECT d.course_title::text AS course_title, d.syllabus_md::text AS syllabus_md, d.updated_at::timestamptz AS updated_at
FROM app_class_syllabus(@class_id::uuid, @org_id::uuid, @account_id::uuid) AS d (course_title, syllabus_md, updated_at);

-- The course media of the student's pending and active classes in the org
-- (MD-T01s; SECURITY DEFINER, migration 00153: courses are owner-RLS). Ids
-- as text, empty for none.
-- name: MemberClassMedia :many
SELECT d.class_id::uuid AS class_id, d.course_owner_id::uuid AS course_owner_id,
       coalesce(d.course_logo_file_id::text, '')::text AS course_logo_file_id,
       coalesce(d.course_banner_file_id::text, '')::text AS course_banner_file_id
FROM app_member_class_media(@org_id::uuid, @account_id::uuid) AS d (class_id, course_owner_id, course_logo_file_id, course_banner_file_id);
