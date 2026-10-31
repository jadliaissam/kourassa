-- Roster imports and entries (M1-T08): every query names org_id and the class.

-- name: CreateRosterImport :one
INSERT INTO roster_imports (id, org_id, class_id, file_id, created_by, headers, rows)
VALUES (@id, @org_id, @class_id, @file_id, @created_by, @headers, @rows)
RETURNING *;

-- name: GetRosterImport :one
SELECT * FROM roster_imports WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: GetRosterImportForUpdate :one
SELECT * FROM roster_imports WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR UPDATE;

-- name: CommitRosterImport :exec
UPDATE roster_imports SET state = 'committed', mapping = @mapping, summary = @summary, committed_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: DiscardRosterImport :exec
UPDATE roster_imports SET state = 'discarded'
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- The class's entries, to tell new rows from updates.
-- name: ListRosterKeys :many
SELECT id, institutional_id, email, group_ids, claimed_by FROM roster_entries
WHERE org_id = @org_id AND class_id = @class_id
LIMIT 20000;

-- name: CreateRosterEntry :exec
INSERT INTO roster_entries (id, org_id, class_id, import_id, institutional_id, name, email, group_ids)
VALUES (@id, @org_id, @class_id, @import_id, sqlc.narg(institutional_id), @name, sqlc.narg(email), @group_ids);

-- An update keeps the ID and email the file leaves empty.
-- name: UpdateRosterEntry :exec
UPDATE roster_entries SET import_id = @import_id, institutional_id = coalesce(sqlc.narg(institutional_id), institutional_id), name = @name,
  email = coalesce(sqlc.narg(email), email), group_ids = @group_ids, state = 'active', updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- A page of the class's active entries by name, with their groups; keyset on
-- (lower(name), id).
-- name: ListRosterEntries :many
SELECT e.id, e.institutional_id, e.name, e.email, e.claimed_by, lower(e.name)::text AS sort_name,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM class_groups g WHERE g.org_id = e.org_id AND g.class_id = e.class_id AND g.id = ANY(e.group_ids)), '[]')::jsonb AS groups
FROM roster_entries e
WHERE e.org_id = @org_id AND e.class_id = @class_id AND e.state = 'active'
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(e.name), e.id) > (sqlc.narg(after_name)::text, sqlc.narg(after_id)::uuid))
ORDER BY lower(e.name), e.id
LIMIT @lim;

-- name: CountRosterEntries :one
SELECT count(*) FILTER (WHERE state = 'active') AS entries,
       count(*) FILTER (WHERE state = 'active' AND claimed_by IS NOT NULL) AS claimed
FROM roster_entries WHERE org_id = @org_id AND class_id = @class_id;
