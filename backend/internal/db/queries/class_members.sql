-- Groups and members of a class (M1-T03): every query names org_id and the class.

-- name: ListClassGroups :many
SELECT g.*, (SELECT count(*) FROM member_groups mg JOIN class_members m ON m.id = mg.member_id AND m.org_id = mg.org_id
             WHERE mg.group_id = g.id AND mg.org_id = g.org_id AND m.status = 'active') AS members
FROM class_groups g
WHERE g.org_id = @org_id AND g.class_id = @class_id
ORDER BY g.kind, g.name;

-- name: GetClassGroup :one
SELECT * FROM class_groups WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: CreateClassGroup :one
INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES (@id, @org_id, @class_id, @kind, @name)
RETURNING *;

-- name: RenameClassGroup :one
UPDATE class_groups SET name = @name WHERE id = @id AND org_id = @org_id AND class_id = @class_id
RETURNING *;

-- name: DeleteClassGroup :execrows
DELETE FROM class_groups WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- A page of members with their groups (kind, name), by name; keyset on
-- (lower(display_name), id). group_id filters one group; unassigned keeps
-- members in no group.
-- name: ListClassMembers :many
SELECT m.id, m.account_id, m.status, m.joined_at, (CASE WHEN m.chat_muted_at IS NOT NULL AND (m.chat_muted_until IS NULL OR m.chat_muted_until > @now::timestamptz) THEN m.chat_muted_at END) AS chat_muted_at,
       (CASE WHEN m.chat_muted_at IS NOT NULL AND m.chat_muted_until > @now::timestamptz THEN m.chat_muted_until END) AS chat_muted_until, app_name(a.display_name, a.display_name_ar) AS display_name, a.email, lower(app_name(a.display_name, a.display_name_ar))::text AS sort_name,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM member_groups mg JOIN class_groups g ON g.id = mg.group_id AND g.org_id = mg.org_id
                 WHERE mg.member_id = m.id AND mg.org_id = m.org_id), '[]')::jsonb AS groups
FROM class_members m
JOIN accounts a ON a.id = m.account_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = @status
  AND (sqlc.narg(group_id)::uuid IS NULL OR EXISTS (
        SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id AND mg.group_id = sqlc.narg(group_id)::uuid))
  AND (NOT @unassigned::boolean OR NOT EXISTS (
        SELECT 1 FROM member_groups mg WHERE mg.member_id = m.id AND mg.org_id = m.org_id))
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(app_name(a.display_name, a.display_name_ar)), m.id) > (sqlc.narg(after_name)::text, sqlc.narg(after_id)::uuid))
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT @lim;

-- A new member (the join flow, M1-T05; the roster import, M1-T08).
-- name: CreateClassMember :one
INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (@id, @org_id, @class_id, @account_id, @status)
RETURNING *;

-- How many of ids are pending or active members of the class (a bulk
-- action is all or nothing).
-- name: CountLiveClassMembers :one
SELECT count(*) FROM class_members
WHERE org_id = @org_id AND class_id = @class_id AND id = ANY(@ids::uuid[]) AND status IN ('pending', 'active');

-- One statement for any number of members (M1-T03 accept: one request, one
-- transaction): each joins the group, leaving its other group of that kind.
-- name: MoveMembersToGroup :execrows
INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind)
SELECT m.id, @group_id, m.class_id, m.org_id, @kind
FROM class_members m
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.id = ANY(@ids::uuid[]) AND m.status IN ('pending', 'active')
ON CONFLICT (member_id, kind) DO UPDATE SET group_id = EXCLUDED.group_id;

-- name: UnassignMembers :execrows
DELETE FROM member_groups
WHERE org_id = @org_id AND class_id = @class_id AND kind = @kind AND member_id = ANY(@ids::uuid[]);

-- name: GetClassMemberForUpdate :one
SELECT * FROM class_members WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR NO KEY UPDATE;

-- name: SetClassMemberStatus :one
UPDATE class_members SET status = @status, updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id
RETURNING *;

-- name: DeleteMemberGroups :exec
DELETE FROM member_groups WHERE member_id = @member_id AND org_id = @org_id;

-- The classes whose class: topic an account follows (M1-T03): a student's
-- active memberships and a professor's own classes, in the active org.
-- name: ClassTopicsFor :many
SELECT cm.class_id FROM class_members cm
WHERE cm.org_id = sqlc.arg(org_id)::uuid AND cm.account_id = sqlc.arg(account_id)::uuid AND cm.status = 'active'
UNION
SELECT c.id FROM classes c
WHERE c.org_id = sqlc.arg(org_id)::uuid AND c.owner_id = sqlc.arg(account_id)::uuid AND c.archived_at IS NULL
ORDER BY 1
LIMIT 500;

-- A removed member's roster claim is released (M1-T09): the entry can be
-- matched to the right student.
-- name: ReleaseRosterClaim :exec
UPDATE roster_entries SET claimed_by = NULL, updated_at = now()
WHERE org_id = @org_id AND class_id = @class_id AND claimed_by = @member_id;

-- Deleting a student from a class permanently (M10-T07c1,
-- docs/specs/class-members.md): the member as the preview and the
-- confirmation read it (any status).
-- name: GetMemberForDeletion :one
SELECT m.id, m.account_id, m.status, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.id = @id AND m.org_id = @org_id AND m.class_id = @class_id;

-- name: MemberDeletionPreview :one
-- scope-exempt: a definer that checks the class is p_actor's in p_org and the member is the class's before reading counts
SELECT app_member_deletion_preview(@org_id::uuid, @class_id::uuid, @member_id::uuid, @actor_id::uuid)::jsonb AS preview;

-- name: DeleteClassMember :one
-- scope-exempt: a definer that checks the class is p_actor's in p_org and the member is the class's before writing
SELECT app_delete_class_member(@org_id::uuid, @class_id::uuid, @member_id::uuid, @actor_id::uuid)::jsonb AS result;
