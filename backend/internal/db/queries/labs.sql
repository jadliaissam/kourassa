-- Labs (M4-T01a): a class's labs and their exercises, the class's owner
-- only (the API checks the class; RLS keeps the org).

-- name: ListLabs :many
SELECT l.id, l.kind, l.title, l.state, l.session_id, l.opens_at, l.closes_at, l.created_at, l.updated_at,
       (SELECT count(*) FROM lab_exercises e WHERE e.lab_id = l.id AND e.org_id = l.org_id)::integer AS exercises,
       s.status AS session_status, coalesce(s.opened_at, s.planned_for) AS session_at,
       a.id AS grade_column_id, a.category_id AS grade_category_id, a.grades_published_at AS grade_published_at
FROM labs l
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
LEFT JOIN assessments a ON a.lab_id = l.id AND a.org_id = l.org_id
WHERE l.class_id = @class_id AND l.org_id = @org_id
ORDER BY l.created_at DESC, l.id DESC
LIMIT 500;

-- The list's progress (UX10-T01s): per lab that is not a draft (the list's
-- 500 newest), the students expected to answer (the class's active
-- members; a live lab's session group only, when it has one: LabStudents'
-- rule), the exercises open to answering (a live lab's released ones), and
-- of the students how many answered every one (finished) or some
-- (in_progress). One read for the whole list.
-- name: LabListProgress :many
WITH ls AS (
  SELECT l.id, l.kind, s.group_id
  FROM labs l
  LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
  WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.state <> 'draft'
  ORDER BY l.created_at DESC, l.id DESC
  LIMIT 500
), gm AS (
  -- The active members of the sessions' groups.
  SELECT mg.group_id, mg.member_id
  FROM member_groups mg
  JOIN class_members m ON m.id = mg.member_id AND m.org_id = mg.org_id AND m.status = 'active'
  WHERE mg.group_id IN (SELECT ls.group_id FROM ls WHERE ls.group_id IS NOT NULL)
    AND mg.class_id = @class_id AND mg.org_id = @org_id
)
SELECT ls.id,
       (CASE WHEN ls.group_id IS NULL
             THEN (SELECT count(*) FROM class_members m WHERE m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active')
             ELSE (SELECT count(*) FROM gm WHERE gm.group_id = ls.group_id) END)::integer AS students,
       coalesce(ex.n, 0)::integer AS exercises,
       coalesce(p.finished, 0)::integer AS finished,
       coalesce(p.in_progress, 0)::integer AS in_progress
FROM ls
LEFT JOIN LATERAL (
  SELECT count(*)::integer AS n FROM lab_exercises e
  WHERE e.lab_id = ls.id AND e.org_id = @org_id AND (ls.kind = 'normal' OR e.released_at IS NOT NULL)
) ex ON true
-- Per lab (its submissions by lab_submissions_lab_idx), each listed
-- student's answers to its open exercises.
LEFT JOIN LATERAL (
  SELECT count(*) FILTER (WHERE a.n >= ex.n) AS finished, count(*) FILTER (WHERE a.n < ex.n) AS in_progress
  FROM (
    SELECT x.member_id, count(*) AS n
    FROM lab_submissions x
    JOIN lab_exercises e ON e.id = x.exercise_id AND e.lab_id = ls.id AND e.org_id = x.org_id
    JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id AND m.class_id = @class_id AND m.status = 'active'
    WHERE x.lab_id = ls.id AND x.org_id = @org_id
      AND (ls.kind = 'normal' OR e.released_at IS NOT NULL)
      AND (ls.group_id IS NULL OR EXISTS (SELECT 1 FROM gm WHERE gm.member_id = x.member_id AND gm.group_id = ls.group_id))
    GROUP BY x.member_id
  ) a
) p ON true;

-- name: CountLabs :one
SELECT count(*)::integer FROM labs WHERE class_id = @class_id AND org_id = @org_id;

-- With its gradebook column (M4-T07), if it is graded.
-- name: GetLab :one
SELECT l.id, l.class_id, l.org_id, l.kind, l.title, l.body_md, l.state, l.session_id, l.opens_at, l.closes_at, l.created_at, l.updated_at,
       s.status AS session_status, coalesce(s.opened_at, s.planned_for) AS session_at,
       a.id AS grade_column_id, a.category_id AS grade_category_id, a.grades_published_at AS grade_published_at,
       l.opened_notified_at, l.auto_release_percent
FROM labs l
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
LEFT JOIN assessments a ON a.lab_id = l.id AND a.org_id = l.org_id
WHERE l.id = @id AND l.class_id = @class_id AND l.org_id = @org_id;

-- name: LockLab :one
SELECT id FROM labs WHERE id = @id AND class_id = @class_id AND org_id = @org_id FOR UPDATE;

-- name: CreateLab :exec
INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES (@id, @org_id, @class_id, @kind, @title, sqlc.narg(session_id));

-- name: UpdateLab :exec
UPDATE labs SET title = @title, body_md = @body_md, session_id = sqlc.narg(session_id), opens_at = sqlc.narg(opens_at),
  closes_at = sqlc.narg(closes_at), updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- A close records its instant (M4-T07); an opening has none.
-- name: SetLabState :exec
UPDATE labs SET state = @state, closed_at = CASE WHEN @state::text = 'closed' THEN now() END, updated_at = now() WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: DeleteLab :execrows
DELETE FROM labs WHERE id = @id AND class_id = @class_id AND org_id = @org_id AND state = 'draft';

-- A session of the class a live lab may be tied to: planned or open.
-- name: LabSession :one
SELECT status FROM attendance_sessions WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- name: ListLabExercises :many
SELECT e.id, e.position, e.title, e.body_md, e.released_at, e.updated_at,
       e.file_id, f.name AS file_name, f.mime AS file_mime, f.size AS file_size
FROM lab_exercises e
LEFT JOIN files f ON f.id = e.file_id AND f.org_id = e.org_id
WHERE e.lab_id = @lab_id AND e.org_id = @org_id
ORDER BY e.position, e.id
LIMIT 200;

-- name: CountLabExercises :one
SELECT count(*)::integer FROM lab_exercises WHERE lab_id = @lab_id AND org_id = @org_id;

-- name: CreateLabExercise :exec
INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title, body_md)
VALUES (@id, @org_id, @class_id, @lab_id, @position, @title, @body_md);

-- name: UpdateLabExercise :execrows
UPDATE lab_exercises SET title = @title, body_md = @body_md, updated_at = now()
WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;

-- name: DeleteLabExercise :execrows
DELETE FROM lab_exercises WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;

-- name: SetLabExercisePosition :execrows
UPDATE lab_exercises SET position = @position WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;

-- After a delete, the positions close up again (0, 1, 2…).
-- name: CloseLabExerciseGap :exec
UPDATE lab_exercises e SET position = x.n
FROM (SELECT i.id, (row_number() OVER (ORDER BY i.position, i.id) - 1)::integer AS n FROM lab_exercises i WHERE i.lab_id = @lab_id AND i.org_id = @org_id) x
WHERE e.id = x.id AND e.position <> x.n;

-- Lab files (M4-T01b): the lab's materials, in the order they were added.
-- name: ListLabFiles :many
SELECT f.id, f.name, f.mime, f.size, lf.created_at
FROM lab_files lf JOIN files f ON f.id = lf.file_id AND f.org_id = lf.org_id
WHERE lf.lab_id = @lab_id AND lf.org_id = @org_id
ORDER BY lf.created_at, f.id
LIMIT 100;

-- name: CountLabFiles :one
SELECT count(*)::integer FROM lab_files WHERE lab_id = @lab_id AND org_id = @org_id;

-- name: AddLabFile :execrows
INSERT INTO lab_files (lab_id, file_id, org_id, class_id) VALUES (@lab_id, @file_id, @org_id, @class_id)
ON CONFLICT DO NOTHING;

-- name: RemoveLabFile :execrows
DELETE FROM lab_files WHERE lab_id = @lab_id AND file_id = @file_id AND org_id = @org_id;

-- An exercise's file; the previous one is returned, to release it.
-- name: SetLabExerciseFile :one
UPDATE lab_exercises e SET file_id = sqlc.narg(file_id), updated_at = now()
FROM lab_exercises old
WHERE e.id = @id AND e.lab_id = @lab_id AND e.org_id = @org_id AND old.id = e.id
RETURNING old.file_id AS previous;

-- The files a lab holds (its materials and its exercises' files), to release
-- before the lab goes. In id order: the files' rows are locked in the order
-- an import (M4-T08) takes them, so the two cannot deadlock.
-- name: LabHeldFiles :many
SELECT x.file_id::uuid AS file_id FROM (
  SELECT lf.file_id FROM lab_files lf WHERE lf.lab_id = @lab_id AND lf.org_id = @org_id
  UNION ALL
  SELECT le.file_id FROM lab_exercises le WHERE le.lab_id = @lab_id AND le.org_id = @org_id AND le.file_id IS NOT NULL
) x
ORDER BY x.file_id;

-- name: LabExerciseFileID :one
SELECT file_id FROM lab_exercises WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;


-- Students (M4-T02a). A student sees a normal lab of a class they are an
-- active member of once it is open (or closed) and its opening has passed
-- (on the database's clock, the same for the lab and its files); never a
-- draft, never a live lab (M4-T03).

-- What a student sees (M4-T02a, M4-T03): a lab of a class they are an
-- active member of, not a draft; a normal lab once its opening has passed,
-- a live lab once its session has opened (of their group, when it has one).
-- A live lab's exercises count once released.
-- With the student's reopen (M4-T06) while it runs (null otherwise).
-- name: MyLabs :many
SELECT l.id, l.kind, l.title, l.state, l.opens_at, l.closes_at,
       (SELECT count(*) FROM lab_exercises e WHERE e.lab_id = l.id AND e.org_id = l.org_id
          AND (l.kind = 'normal' OR e.released_at IS NOT NULL))::integer AS exercises,
       x.until AS extension_until
FROM labs l
JOIN class_members m ON m.class_id = l.class_id AND m.org_id = l.org_id AND m.account_id = @account_id AND m.status = 'active'
LEFT JOIN lab_extensions x ON x.lab_id = l.id AND x.member_id = m.id AND x.org_id = l.org_id AND x.until > @now::timestamptz
WHERE l.class_id = @class_id AND l.org_id = @org_id AND l.state <> 'draft'
  AND (l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= now())
    OR l.kind = 'live' AND EXISTS (
        SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = l.org_id AND s.opened_at IS NOT NULL
          AND (s.group_id IS NULL OR EXISTS (SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))))
ORDER BY coalesce(l.closes_at, 'infinity'::timestamptz), l.created_at DESC, l.id
LIMIT 500;

-- With the student's reopen (M4-T06) while it runs (null otherwise).
-- name: MyLab :one
SELECT l.id, l.kind, l.session_id, l.title, l.body_md, l.state, l.opens_at, l.closes_at, m.id AS member_id,
       x.until AS extension_until
FROM labs l
JOIN class_members m ON m.class_id = l.class_id AND m.org_id = l.org_id AND m.account_id = @account_id AND m.status = 'active'
LEFT JOIN lab_extensions x ON x.lab_id = l.id AND x.member_id = m.id AND x.org_id = l.org_id AND x.until > @now::timestamptz
WHERE l.id = @id AND l.class_id = @class_id AND l.org_id = @org_id AND l.state <> 'draft'
  AND (l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= now())
    OR l.kind = 'live' AND EXISTS (
        SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = l.org_id AND s.opened_at IS NOT NULL
          AND (s.group_id IS NULL OR EXISTS (SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))));

-- A lab file a student may read: a material or an exercise's file of a lab
-- they see (MyLab's rule).
-- name: LabFileStudentReader :one
SELECT EXISTS (
  SELECT 1 FROM labs l
  JOIN class_members m ON m.class_id = l.class_id AND m.org_id = l.org_id AND m.account_id = @account_id AND m.status = 'active'
  WHERE l.org_id = @org_id AND l.state <> 'draft'
    AND (l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= now())
      OR l.kind = 'live' AND EXISTS (
        SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = l.org_id AND s.opened_at IS NOT NULL
          AND (s.group_id IS NULL OR EXISTS (SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))))
    AND (EXISTS (SELECT 1 FROM lab_files lf WHERE lf.lab_id = l.id AND lf.file_id = @file_id::uuid AND lf.org_id = l.org_id)
      OR EXISTS (SELECT 1 FROM lab_exercises le WHERE le.lab_id = l.id AND le.file_id = @file_id::uuid AND le.org_id = l.org_id
                   AND (l.kind = 'normal' OR le.released_at IS NOT NULL)))
)::boolean;

-- The sweeper's batch (a definer, ids only).
-- name: DueLabs :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.class_id::uuid AS class_id FROM app_due_labs(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id);

-- The sweeper closes a due lab once (nothing when closed meanwhile).
-- name: CloseDueLab :execrows
UPDATE labs SET state = 'closed', closed_at = now(), updated_at = now()
WHERE id = @id AND org_id = @org_id AND state = 'open' AND kind = 'normal' AND closes_at <= @now::timestamptz;

-- Submissions (M4-T02b).

-- The student's active membership in the class.
-- name: MyActiveMember :one
SELECT id FROM class_members WHERE class_id = @class_id AND org_id = @org_id AND account_id = @account_id AND status = 'active';

-- name: LabExerciseOf :one
SELECT id, released_at FROM lab_exercises WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;

-- A student's attendance in a live lab's session (M4-T03): present or
-- late lets them answer; none, absent or excused does not.
-- name: MyPresence :one
SELECT status FROM attendance_records WHERE session_id = @session_id AND member_id = @member_id AND org_id = @org_id;

-- The professor releases an exercise of a live lab, once.
-- name: ReleaseLabExercise :execrows
UPDATE lab_exercises SET released_at = now(), updated_at = now()
WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id AND released_at IS NULL;

-- A live lab's session under a shared lock, taken before the lab's row: the
-- session's close (which closes its labs) and a lab's opening wait for each
-- other in that order.
-- name: ShareLockSession :one
SELECT status FROM attendance_sessions WHERE id = @id AND org_id = @org_id FOR SHARE;

-- A session's close closes its open live labs, in its transaction (M4-T03).
-- name: CloseSessionLabs :many
UPDATE labs SET state = 'closed', closed_at = now(), updated_at = now()
WHERE session_id = @session_id AND org_id = @org_id AND kind = 'live' AND state = 'open'
RETURNING id;

-- What a student's save rests on (M4-T02b): the lab under a shared lock
-- (saves run side by side; a close by the professor or the sweeper waits
-- for them, or is seen), the class's and org's read-only state and the
-- owner's status.
-- name: SaveContext :one
SELECT l.kind, l.session_id, l.state, l.closes_at,
       c.archived_at AS class_archived_at, o.archived_at AS org_archived_at,
       (CASE WHEN acc.status <> 'active' THEN acc.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status
FROM labs l
JOIN classes c ON c.id = l.class_id AND c.org_id = l.org_id
JOIN orgs o ON o.id = l.org_id
-- Not an org filter: a professor's account is global (org_id NULL), readable from any scope.
JOIN accounts acc ON acc.id = c.owner_id AND acc.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = l.org_id AND om.professor_id = c.owner_id
WHERE l.id = @id AND l.class_id = @class_id AND l.org_id = @org_id
FOR SHARE OF l;

-- name: LockSubmission :one
SELECT id, rev, text_md FROM lab_submissions WHERE exercise_id = @exercise_id AND member_id = @member_id AND org_id = @org_id FOR UPDATE;

-- A first answer; 0 rows: another save of the same student made it first.
-- name: CreateSubmission :execrows
INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md)
VALUES (@id, @org_id, @class_id, @lab_id, @exercise_id, @member_id, 1, @text_md)
ON CONFLICT (exercise_id, member_id) DO NOTHING;

-- name: UpdateSubmission :exec
UPDATE lab_submissions SET rev = @rev, text_md = @text_md, updated_at = now() WHERE id = @id AND org_id = @org_id;

-- name: CreateRevision :exec
INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) VALUES (@id, @org_id, @class_id, @submission_id, @rev, @text_md);

-- name: AddRevisionFile :exec
INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) VALUES (@revision_id, @file_id, @org_id, @class_id, @position);

-- The files of a submission's latest revision, in order.
-- name: SubmissionFiles :many
SELECT f.id, f.name, f.mime, f.size
FROM lab_submissions s
JOIN lab_revisions r ON r.submission_id = s.id AND r.rev = s.rev AND r.org_id = s.org_id
JOIN lab_revision_files rf ON rf.revision_id = r.id AND rf.org_id = r.org_id
JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
WHERE s.id = @submission_id AND s.org_id = @org_id
ORDER BY rf.position;

-- A student's submissions in a lab.
-- With each one's feedback (M4-T05; null columns: none).
-- name: MySubmissions :many
SELECT s.id, s.exercise_id, s.rev, s.text_md, s.updated_at,
       fb.status AS feedback_status, fb.comment AS feedback_comment, fb.rev AS feedback_rev, fb.updated_at AS feedback_at
FROM lab_submissions s
LEFT JOIN lab_feedback fb ON fb.submission_id = s.id AND fb.org_id = s.org_id
WHERE s.lab_id = @lab_id AND s.member_id = @member_id AND s.org_id = @org_id;

-- The professor's view (M4-T02b; the grid's cells, M4-T04): every
-- submission of a lab, with its student.
-- name: LabSubmissions :many
SELECT s.id, s.exercise_id, s.member_id, app_name(acc.display_name, acc.display_name_ar) AS name, s.rev, s.updated_at, s.created_at,
       (SELECT count(*) FROM lab_revisions r JOIN lab_revision_files rf ON rf.revision_id = r.id AND rf.org_id = r.org_id
        WHERE r.submission_id = s.id AND r.rev = s.rev AND r.org_id = @org_id)::integer AS files,
       fb.status AS feedback_status, fb.rev AS feedback_rev
FROM lab_submissions s
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN lab_feedback fb ON fb.submission_id = s.id AND fb.org_id = s.org_id
WHERE s.lab_id = @lab_id AND s.org_id = @org_id
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), s.member_id, s.exercise_id
LIMIT 20000;

-- name: GetLabSubmission :one
SELECT s.id, s.exercise_id, s.member_id, app_name(acc.display_name, acc.display_name_ar) AS name, s.rev, s.text_md, s.updated_at,
       fb.status AS feedback_status, fb.comment AS feedback_comment, fb.rev AS feedback_rev, fb.updated_at AS feedback_at
FROM lab_submissions s
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN lab_feedback fb ON fb.submission_id = s.id AND fb.org_id = s.org_id
WHERE s.id = @id AND s.lab_id = @lab_id AND s.org_id = @org_id;

-- name: SubmissionRevisions :many
SELECT r.id, r.rev, r.text_md, r.created_at FROM lab_revisions r
WHERE r.submission_id = @submission_id AND r.org_id = @org_id
ORDER BY r.rev DESC
LIMIT 500;

-- name: RevisionFiles :many
SELECT rf.revision_id, f.id, f.name, f.mime, f.size
FROM lab_revision_files rf JOIN files f ON f.id = rf.file_id AND f.org_id = rf.org_id
JOIN lab_revisions r ON r.id = rf.revision_id AND r.org_id = rf.org_id
WHERE r.submission_id = @submission_id AND rf.org_id = @org_id
ORDER BY r.rev DESC, rf.position;

-- A submission file the professor may read: one in a revision of a class
-- they own.
-- name: LabSubmissionFileReader :one
SELECT EXISTS (
  SELECT 1 FROM lab_revision_files rf
  JOIN classes c ON c.id = rf.class_id AND c.org_id = rf.org_id
  WHERE rf.file_id = @file_id AND rf.org_id = @org_id AND c.owner_id = @account_id
)::boolean;

-- The progress grid (M4-T04).

-- A lab of a class the caller owns (the grid's channel is the owner's).
-- name: OwnedLab :one
SELECT l.id, l.class_id FROM labs l
JOIN classes c ON c.id = l.class_id AND c.org_id = l.org_id
WHERE l.id = @id AND l.org_id = @org_id AND c.owner_id = @owner_id;

-- The grid's rows: the class's active students, only the session's group
-- for a live lab whose session has one (who may answer).
-- With each one's reopen (M4-T06; null: none), even past its date.
-- name: LabStudents :many
SELECT m.id AS member_id, app_name(acc.display_name, acc.display_name_ar) AS name, x.until AS extension_until, m.account_id
FROM labs l
JOIN class_members m ON m.class_id = l.class_id AND m.org_id = l.org_id AND m.status = 'active'
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
LEFT JOIN lab_extensions x ON x.lab_id = l.id AND x.member_id = m.id AND x.org_id = l.org_id
WHERE l.id = @lab_id AND l.org_id = @org_id
  AND (s.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id))
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), m.id
LIMIT 2000;

-- Quick feedback (M4-T05).

-- A submission under its row lock (a student's save takes the same lock:
-- the feedback and a new revision are ordered), with its student's account
-- and whether they are told (an active member of an account not disabled:
-- not a removed or pending member, nor a deleted student's "former" one).
-- name: LockLabSubmission :one
SELECT s.id, s.exercise_id, s.member_id, s.rev, m.account_id,
       (m.status = 'active' AND acc.status <> 'disabled')::boolean AS notify,
       -- The bell (M7-T01c): an active member of an active account who
       -- still sees the lab (a live lab's session group, if any).
       (m.status = 'active' AND acc.status = 'active' AND NOT EXISTS (
         SELECT 1 FROM labs l JOIN attendance_sessions x ON x.id = l.session_id AND x.org_id = l.org_id
         WHERE l.id = s.lab_id AND l.org_id = s.org_id AND x.group_id IS NOT NULL
           AND NOT EXISTS (SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = x.group_id)))::boolean AS bell,
       e.title AS exercise_title
FROM lab_submissions s
JOIN class_members m ON m.id = s.member_id AND m.org_id = s.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
JOIN lab_exercises e ON e.id = s.exercise_id AND e.org_id = s.org_id
WHERE s.id = @id AND s.lab_id = @lab_id AND s.org_id = @org_id
FOR UPDATE OF s;

-- name: GetLabFeedback :one
SELECT status, comment, rev FROM lab_feedback WHERE submission_id = @submission_id AND org_id = @org_id;

-- name: SetLabFeedback :exec
INSERT INTO lab_feedback (submission_id, org_id, class_id, status, comment, rev, given_by)
VALUES (@submission_id, @org_id, @class_id, @status, @comment, @rev, @given_by)
ON CONFLICT (submission_id) DO UPDATE SET status = EXCLUDED.status, comment = EXCLUDED.comment, rev = EXCLUDED.rev,
  given_by = EXCLUDED.given_by, updated_at = now();

-- name: DeleteLabFeedback :execrows
DELETE FROM lab_feedback WHERE submission_id = @submission_id AND org_id = @org_id;

-- Per-student reopen (M4-T06).

-- A student the lab may be reopened for: an active member of the lab's
-- class (of the session's group, for a live lab whose session has one: who
-- sees the lab), with their account and whether they are told (an account
-- not disabled).
-- name: LabExtensionMember :one
SELECT m.account_id, (acc.status <> 'disabled')::boolean AS notify,
       -- The bell (M7-T01c): an active account that sees the lab now (a
       -- normal lab past its opening, a live lab whose session opened).
       (acc.status = 'active' AND ((l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= now()))
         OR (l.kind = 'live' AND s.opened_at IS NOT NULL)))::boolean AS bell
FROM labs l
JOIN class_members m ON m.id = @member_id AND m.class_id = l.class_id AND m.org_id = l.org_id AND m.status = 'active'
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = l.org_id
WHERE l.id = @lab_id AND l.org_id = @org_id
  AND (s.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = s.group_id));

-- A member's reopen of a lab, with their account and whether they are told
-- (an active member of an account not disabled).
-- name: GetLabExtension :one
SELECT x.until, m.account_id, (m.status = 'active' AND acc.status <> 'disabled')::boolean AS notify
FROM lab_extensions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE x.lab_id = @lab_id AND x.member_id = @member_id AND x.org_id = @org_id;

-- The save's check: the student's reopen of the lab.
-- name: MyLabExtension :one
SELECT until FROM lab_extensions WHERE lab_id = @lab_id AND member_id = @member_id AND org_id = @org_id;

-- name: SetLabExtension :exec
INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by)
VALUES (@lab_id, @member_id, @org_id, @class_id, @until, @granted_by)
ON CONFLICT (lab_id, member_id) DO UPDATE SET until = EXCLUDED.until, granted_by = EXCLUDED.granted_by, updated_at = now();

-- name: DeleteLabExtension :execrows
DELETE FROM lab_extensions WHERE lab_id = @lab_id AND member_id = @member_id AND org_id = @org_id;

-- Every reopen of a lab with its student (M4-T06), also of a member the
-- grid no longer lists (left the class or the group), so the professor
-- still sees and removes it.
-- name: LabExtensions :many
SELECT x.member_id, app_name(acc.display_name, acc.display_name_ar) AS name, x.until
FROM lab_extensions x
JOIN class_members m ON m.id = x.member_id AND m.org_id = x.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE x.lab_id = @lab_id AND x.org_id = @org_id
ORDER BY lower(app_name(acc.display_name, acc.display_name_ar)), x.member_id
LIMIT 2000;

-- Lab grade (M4-T07): a graded lab's grade is a manual column of the
-- gradebook (20 points) that names it. The class and the lab are locked by
-- the caller.

-- The lab's column, locked.
-- name: LockLabColumn :one
SELECT id, category_id FROM assessments WHERE lab_id = @lab_id AND class_id = @class_id AND org_id = @org_id FOR UPDATE;

-- name: CreateLabColumn :exec
INSERT INTO assessments (id, org_id, class_id, kind, title, category_id, max_points, lab_id)
VALUES (@id, @org_id, @class_id, 'manual', @title, sqlc.narg(category_id), 20, @lab_id);

-- name: SetLabColumnCategory :execrows
UPDATE assessments SET category_id = sqlc.narg(category_id), updated_at = now()
WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id AND category_id IS DISTINCT FROM sqlc.narg(category_id);

-- The column's title follows the lab's.
-- name: SetLabColumnTitle :exec
UPDATE assessments SET title = @title, updated_at = now()
WHERE lab_id = @lab_id AND org_id = @org_id AND title <> @title;

-- Whether the column holds a grade or an override, of any member (a
-- removed one's too): a removal would lose it.
-- name: LabColumnHasEntries :one
SELECT (EXISTS (SELECT 1 FROM grades g WHERE g.assessment_id = @id AND g.org_id = @org_id)
    OR EXISTS (SELECT 1 FROM grade_overrides o WHERE o.assessment_id = @id AND o.org_id = @org_id))::boolean AS held;

-- name: DeleteLabColumn :execrows
DELETE FROM assessments WHERE id = @id AND lab_id = @lab_id AND org_id = @org_id;

-- Import (M4-T08): the source labs picked, share-locked in id order (their
-- exercises and files hold still: every lab write takes the lab's row lock).
-- name: LockImportLabs :many
SELECT id, kind, created_at FROM labs
WHERE id = ANY(@ids::uuid[]) AND class_id = @class_id AND org_id = @org_id
ORDER BY id
FOR SHARE;

-- The files the source labs point to (materials and exercises), with the
-- number of links each gets in the copies.
-- name: ImportLabFileUses :many
SELECT x.file_id::uuid AS file_id, count(*)::integer AS uses FROM (
  SELECT lf.file_id FROM lab_files lf WHERE lf.lab_id = ANY(@lab_ids::uuid[]) AND lf.org_id = @org_id
  UNION ALL
  SELECT e.file_id FROM lab_exercises e WHERE e.lab_id = ANY(@lab_ids::uuid[]) AND e.org_id = @org_id AND e.file_id IS NOT NULL
) x
GROUP BY x.file_id
ORDER BY x.file_id;

-- Those files, the caller's uploaded lab files, locked in id order, one
-- more reference per new link (uses[k] for ids[k]). Answers the files
-- counted: fewer than asked, one is not the caller's or is gone.
-- name: AddImportedLabFileRefs :execrows
UPDATE files f SET ref_count = f.ref_count + n.uses
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS i (id, k)
JOIN unnest(@uses::integer[]) WITH ORDINALITY AS n (uses, k) ON n.k = i.k
WHERE f.id = i.id AND f.org_id = @org_id AND f.owner_id = @owner_id AND f.purpose = 'lab_file' AND f.uploaded_at IS NOT NULL;

-- name: LockImportLabFiles :many
SELECT id FROM files
WHERE id = ANY(@ids::uuid[]) AND org_id = @org_id
ORDER BY id
FOR UPDATE;

-- New drafts copying the source labs: dst[k] copies src[k]'s kind, title
-- and instructions; a live lab takes sessions[k] (the nil uuid: none, a
-- normal lab). No dates.
-- name: ImportLabs :execrows
INSERT INTO labs (id, org_id, class_id, kind, title, body_md, session_id)
SELECT (@dst::uuid[])[m.k], @org_id, @class_id, l.kind, l.title, l.body_md,
       nullif((@sessions::uuid[])[m.k], '00000000-0000-0000-0000-000000000000'::uuid)
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN labs l ON l.id = m.src AND l.class_id = @source_class_id AND l.org_id = @org_id;

-- Their exercises, in order, with their file; none released.
-- name: ImportLabExercises :execrows
INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title, body_md, file_id)
SELECT gen_random_uuid(), @org_id, @class_id, (@dst::uuid[])[m.k], e.position, e.title, e.body_md, e.file_id
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN lab_exercises e ON e.lab_id = m.src AND e.org_id = @org_id;

-- Their materials: the same files, shared, in the source's order (their
-- added instant kept: the list orders by it).
-- name: ImportLabMaterials :execrows
INSERT INTO lab_files (lab_id, file_id, org_id, class_id, created_at)
SELECT (@dst::uuid[])[m.k], lf.file_id, @org_id, @class_id, lf.created_at
FROM unnest(@src::uuid[]) WITH ORDINALITY AS m (src, k)
JOIN lab_files lf ON lf.lab_id = m.src AND lf.org_id = @org_id;

-- The lab's "lab.opened" notification, once (M7-T01c): claimed when its
-- students first see the open lab (a normal lab past its opening date or
-- with none, a live lab whose session opened). Returns whether this call
-- claimed it.
-- name: ClaimLabOpening :execrows
UPDATE labs l SET opened_notified_at = @now::timestamptz
WHERE l.id = @id AND l.org_id = @org_id AND l.state = 'open' AND l.opened_notified_at IS NULL
  AND ((l.kind = 'normal' AND (l.opens_at IS NULL OR l.opens_at <= @now::timestamptz))
    OR (l.kind = 'live' AND EXISTS (
      SELECT 1 FROM attendance_sessions s WHERE s.id = l.session_id AND s.org_id = @org_id AND s.opened_at IS NOT NULL)));

-- A lab's labels and audience for its notifications: its class's title and,
-- for a live lab whose session has a group, that group.
-- name: LabNotice :one
SELECT l.class_id, l.title, c.title AS class_title, s.group_id
FROM labs l
JOIN classes c ON c.id = l.class_id AND c.org_id = @org_id
LEFT JOIN attendance_sessions s ON s.id = l.session_id AND s.org_id = @org_id
WHERE l.id = @id AND l.org_id = @org_id;

-- The sweeper's batch of normal labs whose opening date came (SECURITY
-- DEFINER, migration 00083).
-- name: DueLabOpenings :many
-- scope-exempt: the sweeper's lookup across orgs (a definer returning ids only).
SELECT d.id::uuid AS id, d.org_id::uuid AS org_id, d.class_id::uuid AS class_id
FROM app_due_lab_openings(@now::timestamptz, @lim::integer) AS d (id, org_id, class_id);

-- A session's open live labs not told yet: its opening shows them.
-- name: SessionLabsToTell :many
SELECT id FROM labs
WHERE session_id = @session_id AND org_id = @org_id AND state = 'open' AND opened_notified_at IS NULL
ORDER BY id;

-- Live lab tools (UX10-T02s).

-- The threshold (null: off).
-- name: SetAutoRelease :exec
UPDATE labs SET auto_release_percent = sqlc.narg(percent)::smallint, updated_at = now()
WHERE id = @id AND class_id = @class_id AND org_id = @org_id;

-- The room (the grid's rows present or late in the live lab's session) and
-- those of it with an answer to the exercise: the auto-release's count.
-- name: AutoReleaseCount :one
SELECT count(*)::integer AS room,
       (count(*) FILTER (WHERE EXISTS (
         SELECT 1 FROM lab_submissions s WHERE s.exercise_id = @exercise_id::uuid AND s.member_id = m.id AND s.org_id = m.org_id)))::integer AS answered
FROM labs l
JOIN attendance_sessions x ON x.id = l.session_id AND x.org_id = l.org_id
JOIN attendance_records r ON r.session_id = x.id AND r.org_id = x.org_id AND r.status IN ('present', 'late')
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id AND m.class_id = l.class_id AND m.status = 'active'
WHERE l.id = @lab_id AND l.class_id = @class_id AND l.org_id = @org_id
  AND (x.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = x.group_id));

-- The room's students with what inactivity rests on: their start (check-in,
-- or the record's creation for a manual mark), their last save and last
-- help request in the lab ('epoch': none) and their answers to released
-- exercises.
-- name: LabRoomStudents :many
SELECT m.id AS member_id, coalesce(r.checked_in_at, r.created_at)::timestamptz AS started_at,
       coalesce((SELECT max(s.updated_at) FROM lab_submissions s WHERE s.lab_id = l.id AND s.member_id = m.id AND s.org_id = l.org_id), 'epoch')::timestamptz AS last_save,
       coalesce((SELECT max(h.created_at) FROM lab_help_requests h WHERE h.lab_id = l.id AND h.member_id = m.id AND h.org_id = l.org_id), 'epoch')::timestamptz AS last_help,
       (SELECT count(*) FROM lab_submissions s JOIN lab_exercises e ON e.id = s.exercise_id AND e.org_id = s.org_id
        WHERE s.lab_id = l.id AND s.member_id = m.id AND s.org_id = l.org_id AND e.released_at IS NOT NULL)::integer AS answered
FROM labs l
JOIN attendance_sessions x ON x.id = l.session_id AND x.org_id = l.org_id
JOIN attendance_records r ON r.session_id = x.id AND r.org_id = x.org_id AND r.status IN ('present', 'late')
JOIN class_members m ON m.id = r.member_id AND m.org_id = r.org_id AND m.class_id = l.class_id AND m.status = 'active'
WHERE l.id = @lab_id AND l.class_id = @class_id AND l.org_id = @org_id
  AND (x.group_id IS NULL OR EXISTS (
    SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = x.group_id))
ORDER BY m.id
LIMIT 2000;

-- A first help request; 0 rows: the student has a pending one (the
-- partial unique index decides between two at once).
-- name: CreateHelp :execrows
INSERT INTO lab_help_requests (id, org_id, class_id, lab_id, member_id, exercise_id, note)
VALUES (@id, @org_id, @class_id, @lab_id, @member_id, sqlc.narg(exercise_id), @note)
ON CONFLICT (lab_id, member_id) WHERE state IN ('open', 'taken') DO NOTHING;

-- The student's requests in the lab: how many, the last one's instant
-- ('epoch': none) and whether one is pending.
-- name: MyHelpHistory :one
SELECT count(*)::integer AS n, coalesce(max(created_at), 'epoch')::timestamptz AS last_at,
       (count(*) FILTER (WHERE state IN ('open', 'taken')))::integer AS pending
FROM lab_help_requests
WHERE lab_id = @lab_id AND member_id = @member_id AND org_id = @org_id;

-- name: MyPendingHelp :one
SELECT id, exercise_id, note, state, taken_at, created_at FROM lab_help_requests
WHERE lab_id = @lab_id AND member_id = @member_id AND org_id = @org_id AND state IN ('open', 'taken');

-- name: LockMyPendingHelp :one
SELECT id, exercise_id, note, state, taken_at, created_at FROM lab_help_requests
WHERE lab_id = @lab_id AND member_id = @member_id AND org_id = @org_id AND state IN ('open', 'taken')
FOR UPDATE;

-- A request of the lab under its row lock (a take and a close are ordered),
-- with its student's account.
-- name: LockHelp :one
SELECT h.id, h.member_id, h.exercise_id, h.note, h.state, h.taken_by, h.taken_at, h.created_at, m.account_id, app_name(acc.display_name, acc.display_name_ar) AS name
FROM lab_help_requests h
JOIN class_members m ON m.id = h.member_id AND m.org_id = h.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE h.id = @id AND h.lab_id = @lab_id AND h.org_id = @org_id
FOR UPDATE OF h;

-- name: TakeHelp :exec
UPDATE lab_help_requests SET state = 'taken', taken_by = @taken_by::uuid, taken_at = now()
WHERE id = @id AND org_id = @org_id AND state = 'open';

-- name: CloseHelp :exec
UPDATE lab_help_requests SET state = 'closed', closed_at = now(), closed_reason = @reason::text
WHERE id = @id AND org_id = @org_id AND state <> 'closed';

-- A lab's close closes its pending requests, in its transaction.
-- name: CloseLabsHelp :many
UPDATE lab_help_requests SET state = 'closed', closed_at = now(), closed_reason = 'lab_closed'
WHERE lab_id = ANY (@lab_ids::uuid[]) AND org_id = @org_id AND state IN ('open', 'taken')
RETURNING id, lab_id, member_id, exercise_id;

-- The professor's queue: the pending requests, oldest first.
-- name: LabHelpQueue :many
SELECT h.id, h.member_id, app_name(acc.display_name, acc.display_name_ar) AS name, h.exercise_id, h.note, h.state, h.taken_by, h.taken_at, h.created_at
FROM lab_help_requests h
JOIN class_members m ON m.id = h.member_id AND m.org_id = h.org_id
JOIN accounts acc ON acc.id = m.account_id AND acc.org_id = m.org_id
WHERE h.lab_id = @lab_id AND h.org_id = @org_id AND h.state IN ('open', 'taken')
ORDER BY h.created_at, h.id
LIMIT 500;
