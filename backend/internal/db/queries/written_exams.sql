-- Written exams (WE-T01): a manual column of the gradebook marked by a
-- written_exams row, and the scans of the students' copies. The class is
-- checked or locked as the actor's own before (classes.Owned, Locked).

-- The class's written exams (one when id is set): the column's fields, its
-- copies and the active students who have one, and the active students'
-- typed grades. Newest date first, undated first, then newest.
-- name: ListWrittenExams :many
SELECT a.id, a.title, a.category_id, a.max_points::float8 AS max_points, a.closes_at, a.grades_published_at,
       a.excluded_from_average, w.created_at,
       (SELECT count(*) FROM written_exam_copies c
        JOIN class_members m ON m.id = c.member_id AND m.org_id = c.org_id AND m.status = 'active'
        WHERE c.assessment_id = a.id AND c.org_id = a.org_id)::integer AS copies,
       (SELECT count(DISTINCT c.member_id) FROM written_exam_copies c
        JOIN class_members m ON m.id = c.member_id AND m.org_id = c.org_id AND m.status = 'active'
        WHERE c.assessment_id = a.id AND c.org_id = a.org_id)::integer AS students_with_copies,
       (SELECT count(*) FROM grades g
        JOIN class_members m ON m.id = g.member_id AND m.org_id = g.org_id AND m.status = 'active'
        WHERE g.assessment_id = a.id AND g.org_id = a.org_id)::integer AS marked
FROM written_exams w
JOIN assessments a ON a.id = w.assessment_id AND a.org_id = w.org_id
WHERE w.class_id = @class_id AND w.org_id = @org_id AND (sqlc.narg(id)::uuid IS NULL OR w.assessment_id = sqlc.narg(id)::uuid)
ORDER BY a.closes_at DESC NULLS FIRST, w.created_at DESC, w.assessment_id
LIMIT 200;

-- The class's written exam columns (the gradebook's and the student's
-- views mark them).
-- name: WrittenExamIDs :many
SELECT assessment_id FROM written_exams WHERE class_id = @class_id AND org_id = @org_id;

-- name: CreateWrittenExam :exec
INSERT INTO written_exams (assessment_id, org_id, class_id) VALUES (@assessment_id, @org_id, @class_id);

-- A written exam of the class.
-- name: LockWrittenExam :one
-- The class's row, locked by the caller (classes.Locked), orders the writes;
-- this read only checks the exam is the class's.
SELECT assessment_id FROM written_exams
WHERE assessment_id = @assessment_id AND class_id = @class_id AND org_id = @org_id;

-- An active student of the class: a copy is for one.
-- name: WrittenExamMember :one
SELECT m.id FROM class_members m
WHERE m.id = @member_id AND m.class_id = @class_id AND m.org_id = @org_id AND m.status = 'active';

-- The copies of an exam, by student then upload: the active students' (a
-- removed member's copies stay until the member is deleted, unlisted).
-- name: WrittenExamCopies :many
SELECT c.id, c.member_id, c.created_at, f.id AS file_id, f.name, f.mime, f.size
FROM written_exam_copies c
JOIN files f ON f.id = c.file_id AND f.org_id = c.org_id
JOIN class_members m ON m.id = c.member_id AND m.org_id = c.org_id AND m.status = 'active'
WHERE c.assessment_id = @assessment_id AND c.class_id = @class_id AND c.org_id = @org_id
ORDER BY c.member_id, c.created_at, c.id
LIMIT 20000;

-- name: CountMemberCopies :one
SELECT count(*)::integer FROM written_exam_copies
WHERE assessment_id = @assessment_id AND member_id = @member_id AND org_id = @org_id;

-- name: WrittenExamFileTaken :one
SELECT EXISTS (SELECT 1 FROM written_exam_copies WHERE file_id = @file_id AND org_id = @org_id)::boolean;

-- name: CreateWrittenExamCopy :exec
INSERT INTO written_exam_copies (id, assessment_id, org_id, class_id, member_id, file_id)
VALUES (@id, @assessment_id, @org_id, @class_id, @member_id, @file_id);

-- name: WrittenExamCopy :one
SELECT id, member_id, file_id FROM written_exam_copies
WHERE id = @id AND assessment_id = @assessment_id AND class_id = @class_id AND org_id = @org_id;

-- name: DeleteWrittenExamCopy :execrows
DELETE FROM written_exam_copies WHERE id = @id AND assessment_id = @assessment_id AND org_id = @org_id;

-- The student's own copies of the class's published written exams.
-- name: MyWrittenExamCopies :many
SELECT c.id, c.assessment_id, c.created_at, f.name, f.mime, f.size
FROM written_exam_copies c
JOIN assessments a ON a.id = c.assessment_id AND a.org_id = c.org_id AND a.grades_published_at IS NOT NULL
JOIN files f ON f.id = c.file_id AND f.org_id = c.org_id
WHERE c.member_id = @member_id AND c.class_id = @class_id AND c.org_id = @org_id
ORDER BY c.assessment_id, c.created_at, c.id
LIMIT 2000;

-- One of the student's own copies, of a published exam.
-- name: MyWrittenExamCopy :one
SELECT c.file_id FROM written_exam_copies c
JOIN assessments a ON a.id = c.assessment_id AND a.org_id = c.org_id AND a.grades_published_at IS NOT NULL
WHERE c.id = @id AND c.assessment_id = @assessment_id AND c.member_id = @member_id AND c.class_id = @class_id AND c.org_id = @org_id;
