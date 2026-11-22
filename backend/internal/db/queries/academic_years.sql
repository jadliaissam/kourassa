-- Academic years and semesters of the scoped org (RLS: org_isolation). Every
-- query also names org_id itself (scope lint).

-- name: ListAcademicYears :many
SELECT * FROM academic_years
WHERE org_id = @org_id
ORDER BY starts_on DESC, id
LIMIT 100;

-- Newest first, like the years: if the cap is ever reached, the oldest
-- years' semesters are the ones left out (the service sorts by date).
-- name: ListSemesters :many
SELECT * FROM semesters
WHERE org_id = @org_id
ORDER BY starts_on DESC, id
LIMIT 1000;

-- name: GetAcademicYearForUpdate :one
SELECT * FROM academic_years WHERE id = @id AND org_id = @org_id FOR UPDATE;

-- name: GetAcademicYearInOrg :one
SELECT * FROM academic_years WHERE id = @id AND org_id = @org_id;

-- name: CreateAcademicYear :one
INSERT INTO academic_years (id, org_id, label, starts_on, ends_on)
VALUES (@id, @org_id, @label, @starts_on, @ends_on)
RETURNING *;

-- name: UpdateAcademicYear :one
UPDATE academic_years SET label = @label, starts_on = @starts_on, ends_on = @ends_on
WHERE id = @id AND org_id = @org_id
RETURNING *;

-- name: DeleteAcademicYear :execrows
DELETE FROM academic_years WHERE id = @id AND org_id = @org_id;

-- A year's semesters (a year may not shrink past them, nor be deleted while
-- it has any).
-- name: ListSemestersOfYear :many
SELECT * FROM semesters
WHERE org_id = @org_id AND year_id = @year_id
ORDER BY starts_on, id
LIMIT 100;

-- name: GetSemesterForUpdate :one
SELECT * FROM semesters WHERE id = @id AND org_id = @org_id AND year_id = @year_id FOR UPDATE;

-- name: CreateSemester :one
INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on)
VALUES (@id, @org_id, @year_id, @label, @starts_on, @ends_on)
RETURNING *;

-- name: UpdateSemester :one
UPDATE semesters SET label = @label, starts_on = @starts_on, ends_on = @ends_on
WHERE id = @id AND org_id = @org_id AND year_id = @year_id
RETURNING *;

-- name: DeleteSemester :execrows
DELETE FROM semesters WHERE id = @id AND org_id = @org_id AND year_id = @year_id;
