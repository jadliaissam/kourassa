-- No RETURNING: it needs SELECT visibility, which a platform event (org_id
-- NULL) written outside the admin role does not have.
-- name: InsertAudit :exec
INSERT INTO audit_log (id, org_id, actor_id, impersonator_id, action, target_type, target_id, meta)
VALUES (@id, sqlc.narg(org_id), sqlc.narg(actor_id), sqlc.narg(impersonator_id), @action,
        sqlc.narg(target_type), sqlc.narg(target_id), @meta);

-- name: ListOrgAudit :many
SELECT * FROM audit_log
WHERE org_id = @org_id
ORDER BY at DESC, id DESC
LIMIT @lim;

-- The admin's audit view: newest first, keyset on (at, id); every filter is
-- optional. action_prefix matches "invite." as well as "invite.created".
-- name: ListAuditForAdmin :many
-- scope-exempt: the platform admin reads across orgs (audit_log admin clause); the org filter is optional
SELECT l.id, l.at, l.org_id, l.actor_id, l.impersonator_id, l.action, l.target_type, l.target_id, l.meta,
       o.name AS org_name, a.email AS actor_email, coalesce(app_name(a.display_name, a.display_name_ar), '')::text AS actor_name, o.timezone AS org_timezone
FROM audit_log l
LEFT JOIN orgs o ON o.id = l.org_id
LEFT JOIN accounts a ON a.id = l.actor_id
WHERE (sqlc.narg(org_id)::uuid IS NULL OR l.org_id = sqlc.narg(org_id)::uuid)
  AND (sqlc.narg(actor_id)::uuid IS NULL OR l.actor_id = sqlc.narg(actor_id)::uuid)
  AND (sqlc.narg(action_prefix)::text IS NULL OR starts_with(l.action, sqlc.narg(action_prefix)::text))
  AND (sqlc.narg(since)::timestamptz IS NULL OR l.at >= sqlc.narg(since)::timestamptz)
  AND (sqlc.narg(until)::timestamptz IS NULL OR l.at < sqlc.narg(until)::timestamptz)
  AND (sqlc.narg(before_id)::uuid IS NULL OR (l.at, l.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY l.at DESC, l.id DESC
LIMIT @lim;
