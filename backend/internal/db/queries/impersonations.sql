-- Read-only impersonation (docs/specs/impersonation.md). Platform admin only
-- (RLS); the reason lives here, not in audit_log.meta.

-- name: InsertImpersonation :exec
INSERT INTO impersonations (id, admin_id, account_id, org_id, session_id, reason)
VALUES (@id, @admin_id, @account_id, @org_id, @session_id, @reason);
