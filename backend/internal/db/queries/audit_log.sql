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
