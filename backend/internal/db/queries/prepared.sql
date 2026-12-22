-- Prepared student accounts (PA-T01s, migration 00187, docs/specs/roster.md
-- "Accounts for the list's remaining students"): every query names org_id.
-- An account is prepared while a professor made it and nobody has claimed
-- it yet: no password, no Google identity, an unproven address.

-- The class's active entries no member claims, by the shown name.
-- name: ListUnclaimedRosterEntries :many
SELECT e.id, app_name(e.name, e.name_ar)::text AS name, coalesce(app_alt_name(e.name, e.name_ar), '')::text AS alt_name,
       e.institutional_id, e.email,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM class_groups g WHERE g.org_id = e.org_id AND g.class_id = e.class_id AND g.id = ANY(e.group_ids)), '[]')::jsonb AS groups
FROM roster_entries e
WHERE e.org_id = @org_id AND e.class_id = @class_id AND e.state = 'active' AND e.claimed_by IS NULL
ORDER BY lower(app_name(e.name, e.name_ar)), e.id
LIMIT @lim;

-- A student account the professor prepares from a list's entry.
-- name: CreatePreparedAccount :one
INSERT INTO accounts (id, kind, org_id, email, display_name, display_name_ar, prepared_at)
VALUES (@id, 'student', @org_id, @email, @display_name, sqlc.narg(display_name_ar), now())
RETURNING id;

-- The org's student account holding an address as its signup address, with
-- whether it is still an unclaimed prepared account.
-- name: OrgStudentByEmail :one
SELECT a.id, (a.prepared_at IS NOT NULL AND a.password_hash IS NULL AND a.google_sub IS NULL
              AND a.email_verified_at IS NULL AND a.status = 'active')::boolean AS prepared
FROM accounts a
WHERE a.org_id = @org_id AND a.kind = 'student' AND lower(a.email) = lower(@email::text);

-- Whether a student of the org already has this ID (declared or matched):
-- that student likely already has an account, to match instead.
-- name: OrgIDTaken :one
SELECT EXISTS (SELECT 1 FROM student_profiles p
               WHERE p.org_id = @org_id AND p.institutional_id = @institutional_id)::boolean;

-- The class's members (any status but removed) whose account is an
-- unclaimed prepared account, by the shown name.
-- name: ListPreparedMembers :many
SELECT m.id AS member_id, m.account_id, app_name(a.display_name, a.display_name_ar)::text AS display_name,
       coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, p.institutional_id
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
LEFT JOIN student_profiles p ON p.account_id = m.account_id AND p.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status <> 'removed'
  AND a.prepared_at IS NOT NULL AND a.password_hash IS NULL AND a.google_sub IS NULL AND a.email_verified_at IS NULL AND a.status = 'active'
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), m.id
LIMIT @lim;

-- A member of the class with its account, the account locked: the merge
-- re-checks under it that a prepared account is still unclaimed.
-- name: GetMergeMember :one
SELECT m.id AS member_id, m.status AS member_status, a.id AS account_id, a.kind, a.status, a.email, a.email_verified_at, a.password_hash,
       (a.prepared_at IS NOT NULL AND a.password_hash IS NULL AND a.google_sub IS NULL AND a.email_verified_at IS NULL)::boolean AS prepared
FROM class_members m
JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
WHERE m.id = @id AND m.org_id = @org_id AND m.class_id = @class_id
FOR UPDATE OF a;

-- A student's own membership in the class, made a request (rejected) for
-- the merge: one that holds no record is then dropped by the merge, as a
-- request is; one that does stays a conflict and the merge rolls back.
-- name: SetMemberRejectedForMerge :execrows
UPDATE class_members SET status = 'rejected'
WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND status IN ('active', 'removed');

-- Whether a signup address in the org is an unclaimed prepared account
-- (the signup tells its student to claim it with "forgot password").
-- name: IsPreparedAddress :one
SELECT EXISTS (SELECT 1 FROM accounts a
               WHERE a.org_id = @org_id AND a.kind = 'student' AND lower(a.email) = lower(@email::text)
                 AND a.prepared_at IS NOT NULL AND a.password_hash IS NULL AND a.google_sub IS NULL
                 AND a.email_verified_at IS NULL AND a.status = 'active')::boolean;

-- An account's membership in the class, any status.
-- name: GetClassMemberByAccount :one
SELECT m.id, m.status FROM class_members m
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.account_id = @account_id;
