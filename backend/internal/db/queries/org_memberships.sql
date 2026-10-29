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
