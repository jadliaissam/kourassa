-- Feedback (M1-T24): professors write in their active org; the platform
-- admin reads every org's (feedback_admin_read) and changes one in its org's
-- scope.

-- name: CreateFeedback :one
INSERT INTO feedback (id, org_id, account_id, page, app_sha, body, file_id)
VALUES (@id, @org_id, @account_id, @page, @app_sha, @body, sqlc.narg(file_id))
RETURNING *;

-- The admin list, newest first; keyset on (created_at, id); open_only
-- leaves the handled ones out.
-- name: ListFeedback :many
-- scope-exempt: the platform admin's cross-org read (policy feedback_admin_read); the route is Platform only
SELECT f.*, o.name AS org_name, app_name(a.display_name, a.display_name_ar) AS author_name, a.email AS author_email, o.timezone AS org_timezone
FROM feedback f
JOIN orgs o ON o.id = f.org_id
JOIN accounts a ON a.id = f.account_id
WHERE (NOT @open_only::boolean OR f.handled_at IS NULL)
  AND (sqlc.narg(before_id)::uuid IS NULL OR (f.created_at, f.id) < (sqlc.narg(before_at)::timestamptz, sqlc.narg(before_id)::uuid))
ORDER BY f.created_at DESC, f.id DESC
LIMIT @lim;

-- name: GetFeedbackOrg :one
-- scope-exempt: the platform admin finds the row's org (policy feedback_admin_read), then writes in that org's scope
SELECT org_id FROM feedback WHERE id = @id;

-- Sets or clears handled; an unchanged state changes nothing (no row).
-- name: SetFeedbackHandled :one
UPDATE feedback SET handled_at = sqlc.narg(handled_at), handled_by = sqlc.narg(handled_by)
WHERE id = @id AND org_id = @org_id AND (handled_at IS NULL) <> (sqlc.narg(handled_at)::timestamptz IS NULL)
RETURNING *;

-- The addresses feedback is emailed to: the active platform admins.
-- name: PlatformAdminRecipients :many
-- scope-exempt: global rows (org_id NULL), readable from any scope; addresses for the feedback email only
SELECT email, locale FROM accounts WHERE kind = 'platform_admin' AND status = 'active' AND org_id IS NULL ORDER BY created_at LIMIT 10;
