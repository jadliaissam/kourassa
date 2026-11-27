-- name: AddOrgMembership :one
INSERT INTO org_memberships (org_id, professor_id)
VALUES (@org_id, @professor_id)
RETURNING *;

-- name: ListOrgMemberships :many
SELECT * FROM org_memberships
WHERE org_id = @org_id
ORDER BY professor_id
LIMIT 500;

-- name: ListMembershipsOfProfessor :many
-- scope-exempt: a professor lists their own memberships for the org switcher; the own_memberships policy limits it
SELECT * FROM org_memberships
WHERE professor_id = @professor_id
ORDER BY org_id
LIMIT 100;

-- name: SetOrgMembershipStatus :execrows
UPDATE org_memberships SET status = @status
WHERE org_id = @org_id AND professor_id = @professor_id;

-- name: DeleteOrgMembership :execrows
DELETE FROM org_memberships
WHERE org_id = @org_id AND professor_id = @professor_id;

-- name: IsActiveMember :one
SELECT EXISTS (
  SELECT 1 FROM org_memberships
  WHERE org_id = @org_id AND professor_id = @professor_id AND status = 'active'
) AS active;

-- The org switcher's list: the professor's active memberships in orgs that are
-- not archived, by name.
-- name: ListMyOrgs :many
-- scope-exempt: a professor lists their own memberships; the own_memberships policy limits it
SELECT o.id, o.name, o.slug, o.timezone, o.logo_file_id
FROM org_memberships m JOIN orgs o ON o.id = m.org_id
WHERE m.professor_id = @professor_id AND m.status = 'active' AND o.archived_at IS NULL
ORDER BY lower(o.name), o.id
LIMIT 100;

-- Invite acceptance: a new membership, or a disabled one made active again.
-- name: UpsertActiveMembership :exec
INSERT INTO org_memberships (org_id, professor_id) VALUES (@org_id, @professor_id)
ON CONFLICT (org_id, professor_id) DO UPDATE SET status = 'active';
