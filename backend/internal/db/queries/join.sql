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
       o.archived_at AS org_archived_at,
       (CASE WHEN a.status <> 'active' THEN a.status WHEN om.status IS DISTINCT FROM 'active' THEN 'disabled' ELSE 'active' END)::text AS owner_status,
       a.display_name AS professor_name,
       m.id AS member_id, coalesce(m.status, '')::text AS member_status, m.joined_at AS member_joined_at
FROM classes c
JOIN orgs o ON o.id = c.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
LEFT JOIN org_memberships om ON om.org_id = c.org_id AND om.professor_id = c.owner_id
LEFT JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = @account_id
WHERE c.id = @class_id AND c.org_id = @org_id;

-- A student's classes (pending and active), newest first.
-- name: MyClasses :many
SELECT m.id AS member_id, m.status, m.joined_at, c.id AS class_id, c.title, a.display_name AS professor_name
FROM class_members m
JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id
-- Not an org filter: a professor's account is global (org_id NULL).
JOIN accounts a ON a.id = c.owner_id AND a.org_id IS NULL
WHERE m.org_id = @org_id AND m.account_id = @account_id AND m.status IN ('pending', 'active')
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
SELECT done.id, done.account_id, a.email, a.locale
FROM done JOIN accounts a ON a.id = done.account_id AND a.org_id IS NOT NULL; -- the members are the org's students
