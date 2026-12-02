-- The platform admin's home (M0-T23): counts across orgs, read in the
-- admin's scope (the admin read policies of invites, files and audit_log).
-- Counts and IDs only, never student data.

-- Invites count in active orgs only, like the list below.
-- name: AdminHomeCounts :one
-- scope-exempt: the platform admin counts across orgs (invites admin read; professors are global accounts)
SELECT
  (SELECT count(*) FROM orgs o WHERE o.archived_at IS NULL) AS orgs,
  (SELECT count(*) FROM accounts a WHERE a.kind = 'professor' AND a.status = 'active' AND a.org_id IS NULL) AS professors,
  (SELECT count(*) FROM accounts a WHERE a.kind = 'professor' AND a.status = 'active' AND a.org_id IS NULL
     AND a.last_seen_at >= sqlc.arg(since)::timestamptz) AS professors_seen,
  (SELECT count(*) FROM invites i JOIN orgs o ON o.id = i.org_id WHERE i.accepted_at IS NULL AND i.revoked_at IS NULL
     AND o.archived_at IS NULL AND i.expires_at > sqlc.arg(now)::timestamptz) AS invites_pending,
  (SELECT count(*) FROM invites i JOIN orgs o ON o.id = i.org_id WHERE i.accepted_at IS NULL AND i.revoked_at IS NULL
     AND o.archived_at IS NULL AND i.expires_at <= sqlc.arg(now)::timestamptz) AS invites_expired,
  (SELECT count(*) FROM invites i JOIN orgs o ON o.id = i.org_id
     WHERE o.archived_at IS NULL AND i.accepted_at >= sqlc.arg(since)::timestamptz) AS invites_accepted;

-- Open invites (neither accepted nor revoked) of active orgs: expired ones
-- first (they need a resend), then pending, newest first in each.
-- name: AdminHomeOpenInvites :many
-- scope-exempt: the platform admin lists across orgs (invites admin read)
SELECT i.id, i.org_id, o.name AS org_name, i.email, i.expires_at, i.created_at, o.timezone AS org_timezone
FROM invites i
JOIN orgs o ON o.id = i.org_id
WHERE i.accepted_at IS NULL AND i.revoked_at IS NULL AND o.archived_at IS NULL
ORDER BY (i.expires_at <= sqlc.arg(now)::timestamptz) DESC, i.created_at DESC, i.id
LIMIT @lim;

-- Uploaded files only, like the usage view (GET /app/admin/files/usage).
-- name: AdminHomeFileTotals :one
-- scope-exempt: the platform admin reads across orgs (files admin_read)
SELECT count(*) AS files, coalesce(sum(size), 0)::bigint AS bytes
FROM files
WHERE uploaded_at IS NOT NULL;

-- name: AdminHomeTopOrgUsage :many
-- scope-exempt: the platform admin reads across orgs (files admin_read)
SELECT f.org_id::uuid AS org_id, o.name AS org_name, count(*) AS files, sum(f.size)::bigint AS bytes
FROM files f
JOIN orgs o ON o.id = f.org_id
WHERE f.org_id IS NOT NULL AND f.uploaded_at IS NOT NULL
GROUP BY f.org_id, o.name
ORDER BY bytes DESC, f.org_id
LIMIT @lim;

-- name: AdminHomeTopProfessorUsage :many
-- scope-exempt: the platform admin reads across professors (files admin_read; professors are global accounts)
SELECT f.owner_id AS account_id, app_name(a.display_name, a.display_name_ar) AS display_name, count(*) AS files, sum(f.size)::bigint AS bytes
FROM files f
JOIN accounts a ON a.id = f.owner_id
WHERE f.org_id IS NULL AND f.uploaded_at IS NOT NULL
GROUP BY f.owner_id, a.id
ORDER BY bytes DESC, f.owner_id
LIMIT @lim;

-- name: DatabaseSize :one
SELECT pg_database_size(current_database())::bigint AS bytes;

-- The accounts whose user: topic gets admin.home_changed. Global accounts
-- are visible from any scope (an invite acceptance runs in the org's).
-- name: ListPlatformAdminIDs :many
SELECT id FROM accounts
WHERE kind = 'platform_admin' AND status = 'active' AND org_id IS NULL
ORDER BY id;

-- The M1 counters (M1-T26), across orgs (SECURITY DEFINER, migration 00033).
-- name: AdminHomeActivity :one
SELECT d.classes::bigint AS classes, d.students::bigint AS students, d.sessions_week::bigint AS sessions_week,
       d.professors_without_class::bigint AS professors_without_class
FROM app_admin_activity(@since::timestamptz) AS d (classes, students, sessions_week, professors_without_class);

-- The quiz counters (M3-T21), across orgs (SECURITY DEFINER, migration 00063).
-- name: AdminHomeQuizActivity :one
SELECT d.quizzes_open::bigint AS quizzes_open, d.attempts_week::bigint AS attempts_week, d.publications_week::bigint AS publications_week
FROM app_admin_quiz_activity(@since::timestamptz) AS d (quizzes_open, attempts_week, publications_week);
