-- name: CreateOrg :one
INSERT INTO orgs (id, name, slug, timezone, locale_default)
VALUES (@id, @name, @slug, @timezone, @locale_default)
RETURNING *;

-- name: GetOrg :one
SELECT * FROM orgs WHERE id = @id;

-- name: GetOrgForUpdate :one
SELECT * FROM orgs WHERE id = @id FOR UPDATE;

-- ListOrgs is keyset-paginated on (lower(name), id). status: 'active',
-- 'archived' or 'all'. after_name/after_id: the last row of the previous page
-- (its name as stored; lowered here, like the sort key), both NULL for the
-- first page.
-- name: ListOrgs :many
SELECT * FROM orgs
WHERE (@status::text = 'all' OR (@status::text = 'archived') = (archived_at IS NOT NULL))
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(name), id) > (lower(sqlc.narg(after_name)::text), sqlc.narg(after_id)::uuid))
ORDER BY lower(name), id
LIMIT @lim;

-- name: UpdateOrgSettings :one
UPDATE orgs
SET name = @name, slug = @slug, timezone = @timezone, locale_default = @locale_default,
    upload_max_bytes = sqlc.narg(upload_max_bytes), upload_types = sqlc.narg(upload_types)::text[],
    grade_email_enabled = @grade_email_enabled
WHERE id = @id
RETURNING *;

-- The org's public surveys opt-in (SV-T01s).
-- name: SetOrgPublicSurveys :one
UPDATE orgs SET public_surveys_enabled = @enabled WHERE id = @id
RETURNING *;

-- Archiving keeps the first archive time; unarchiving clears it.
-- name: SetOrgArchived :one
UPDATE orgs
SET archived_at = CASE WHEN @archived::boolean THEN coalesce(archived_at, now()) ELSE NULL END
WHERE id = @id
RETURNING *;

-- name: SetOrgLogo :one
UPDATE orgs SET logo_file_id = sqlc.narg(logo_file_id) WHERE id = @id
RETURNING *;

-- The org's banner (MD-T01s), set and removed like the logo.
-- name: SetOrgBanner :one
UPDATE orgs SET banner_file_id = sqlc.narg(banner_file_id) WHERE id = @id
RETURNING *;
