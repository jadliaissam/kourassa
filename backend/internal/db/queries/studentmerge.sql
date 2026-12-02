-- Merging duplicate student accounts (M10-T07a): the platform admin, in
-- one org's scope. Spec: docs/specs/student-merge.md.

-- The look-up: an org's students whose name, email or institutional ID
-- holds pattern (a lower-case LIKE pattern, wildcards escaped by the
-- caller), "former" accounts never listed; by name, at most @lim.
-- name: SearchMergeStudents :many
SELECT a.id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, a.status, p.institutional_id, a.created_at, a.last_seen_at,
       (SELECT count(*) FROM class_members m WHERE m.org_id = @org_id AND m.account_id = a.id)::integer AS classes
FROM accounts a
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = @org_id
WHERE a.org_id = @org_id AND a.kind = 'student' AND a.email NOT LIKE 'former-%@deleted.invalid'
  AND ((lower(a.display_name) LIKE @pattern::text OR lower(a.display_name_ar) LIKE @pattern::text) OR lower(a.email) LIKE @pattern::text OR lower(p.institutional_id) LIKE @pattern::text)
ORDER BY lower(app_name(a.display_name, a.display_name_ar)), a.id
LIMIT @lim;

-- One account of the preview, with its identity (institutional ID and
-- email), so the admin keeps the right one.
-- name: GetMergeStudent :one
SELECT a.id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, a.status, p.institutional_id, p.institutional_email, a.created_at, a.last_seen_at
FROM accounts a
LEFT JOIN student_profiles p ON p.account_id = a.id AND p.org_id = @org_id
WHERE a.id = @id AND a.org_id = @org_id AND a.kind = 'student' AND a.email NOT LIKE 'former-%@deleted.invalid';

-- name: StudentMergePreview :one
-- scope-exempt: a definer reading one org's two accounts (p_org), ids and counts only
SELECT app_student_merge_preview(@org_id::uuid, @keep_id::uuid, @absorb_id::uuid)::jsonb AS plan;

-- name: MergeStudents :one
-- scope-exempt: a definer that checks both accounts belong to p_org before writing
SELECT app_merge_students(@org_id::uuid, @keep_id::uuid, @absorb_id::uuid, @actor_id::uuid)::jsonb AS result;
