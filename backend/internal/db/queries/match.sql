-- Roster matching and ID reviews (M1-T09): every query names org_id.
-- A roster ID matches a profile ID once both are reduced to letters and
-- digits in upper case (profiles store that form; roster IDs may hold
-- ". _ / -").

-- The class's active members without a claimed entry, each with the
-- unclaimed active entries that match its ID or verified institutional
-- email (no entry: one row with NULL entry columns, an unmatched member).
-- name: RosterMatches :many
WITH mb AS (
  SELECT m.id AS member_id, m.account_id, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email,
         p.institutional_id AS profile_id,
         CASE WHEN p.institutional_email_verified_at IS NOT NULL THEN lower(p.institutional_email) END AS profile_email
  FROM class_members m
  JOIN accounts a ON a.id = m.account_id AND a.org_id = m.org_id
  LEFT JOIN student_profiles p ON p.account_id = m.account_id AND p.org_id = m.org_id
  WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
    AND NOT EXISTS (SELECT 1 FROM roster_entries c WHERE c.org_id = m.org_id AND c.class_id = m.class_id AND c.claimed_by = m.id)
)
SELECT mb.member_id, mb.account_id, mb.display_name, mb.alt_name, mb.email, mb.profile_id, coalesce(mb.profile_email, '')::text AS profile_email,
       e.id AS entry_id, coalesce(app_name(e.name, e.name_ar), '')::text AS entry_name, coalesce(app_alt_name(e.name, e.name_ar), '')::text AS entry_alt_name, e.institutional_id AS entry_institutional_id, e.email AS entry_email,
       coalesce(mb.profile_id IS NOT NULL AND upper(regexp_replace(e.institutional_id, '[^A-Za-z0-9]', '', 'g')) = mb.profile_id, false)::boolean AS by_id,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM class_groups g WHERE g.org_id = e.org_id AND g.class_id = e.class_id AND g.id = ANY(e.group_ids)), '[]')::jsonb AS entry_groups
FROM mb
LEFT JOIN roster_entries e ON e.org_id = @org_id AND e.class_id = @class_id AND e.state = 'active' AND e.claimed_by IS NULL
  AND ((mb.profile_id IS NOT NULL AND upper(regexp_replace(e.institutional_id, '[^A-Za-z0-9]', '', 'g')) = mb.profile_id)
       OR (mb.profile_email IS NOT NULL AND lower(e.email) = mb.profile_email))
ORDER BY lower(mb.display_name), mb.member_id, lower(app_name(e.name, e.name_ar)), e.id
LIMIT @lim;

-- name: GetRosterEntryForUpdate :one
SELECT * FROM roster_entries
WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND state = 'active'
FOR UPDATE;

-- An active member of the class, locked; its profile is locked next
-- (LockStudentProfile) so what a match compares cannot change meanwhile.
-- name: GetMatchMember :one
SELECT m.id, m.account_id,
       EXISTS (SELECT 1 FROM roster_entries c WHERE c.org_id = m.org_id AND c.class_id = m.class_id AND c.claimed_by = m.id) AS claimed
FROM class_members m
WHERE m.id = @id AND m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
FOR NO KEY UPDATE;

-- name: ClaimRosterEntry :exec
UPDATE roster_entries SET claimed_by = @member_id, updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id AND claimed_by IS NULL;

-- The entry's groups become the member's (one per kind, replacing theirs;
-- DISTINCT ON keeps one per kind even if an entry ever held two).
-- name: ApplyEntryGroups :exec
INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind)
SELECT DISTINCT ON (g.kind) @member_id::uuid, g.id, g.class_id, g.org_id, g.kind
FROM class_groups g
WHERE g.org_id = @org_id AND g.class_id = @class_id AND g.id = ANY(@group_ids::uuid[])
ORDER BY g.kind, g.name
ON CONFLICT (member_id, kind) DO UPDATE SET group_id = EXCLUDED.group_id;

-- The student's ID, confirmed (a roster match or an approved review).
-- name: ConfirmInstitutionalID :exec
UPDATE student_profiles SET institutional_id = sqlc.narg(institutional_id),
       institutional_id_confirmed_at = CASE WHEN sqlc.narg(institutional_id)::text IS NULL THEN NULL ELSE now() END,
       updated_at = now()
WHERE account_id = @account_id AND org_id = @org_id;

-- The pending ID reviews of the class's active students, oldest first.
-- name: ClassIdentityReviews :many
SELECT r.id, r.account_id, r.old_institutional_id, r.new_institutional_id, r.created_at, app_name(a.display_name, a.display_name_ar) AS display_name, coalesce(app_alt_name(a.display_name, a.display_name_ar), '')::text AS alt_name, a.email, m.id AS member_id
FROM identity_reviews r
JOIN class_members m ON m.account_id = r.account_id AND m.org_id = r.org_id AND m.class_id = @class_id AND m.status = 'active'
  -- The professor whose roster matched the student reviews: a confirmed ID
  -- came from a roster, and a class without one has no basis to judge.
  AND EXISTS (SELECT 1 FROM roster_entries e WHERE e.org_id = m.org_id AND e.class_id = m.class_id AND e.claimed_by = m.id)
JOIN accounts a ON a.id = r.account_id AND a.org_id = r.org_id
WHERE r.org_id = @org_id AND r.status = 'pending'
ORDER BY r.created_at, r.id
LIMIT 200;

-- A pending review of an active student of the class, locked.
-- name: GetClassIdentityReviewForUpdate :one
SELECT r.* FROM identity_reviews r
WHERE r.id = @id AND r.org_id = @org_id AND r.status = 'pending'
  AND EXISTS (SELECT 1 FROM class_members m
              JOIN roster_entries e ON e.org_id = m.org_id AND e.class_id = m.class_id AND e.claimed_by = m.id
              WHERE m.account_id = r.account_id AND m.org_id = r.org_id AND m.class_id = @class_id AND m.status = 'active')
FOR UPDATE OF r;

-- name: DecideIdentityReview :exec
UPDATE identity_reviews SET status = @status, decided_by = @decided_by, decided_at = now()
WHERE id = @id AND org_id = @org_id AND status = 'pending';
