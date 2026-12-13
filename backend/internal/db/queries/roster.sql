-- Roster imports and entries (M1-T08): every query names org_id and the class.

-- name: CreateRosterImport :one
INSERT INTO roster_imports (id, org_id, class_id, file_id, created_by, headers, rows)
VALUES (@id, @org_id, @class_id, @file_id, @created_by, @headers, @rows)
RETURNING *;

-- A class's open inline drafts (roster_import, no file) made since a time:
-- the inline route refuses one more past its cap.
-- name: CountInlineRosterDrafts :one
SELECT count(*)::integer FROM roster_imports
WHERE org_id = @org_id AND class_id = @class_id AND file_id IS NULL AND state = 'draft' AND created_at > @since;

-- name: GetRosterImport :one
SELECT * FROM roster_imports WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: GetRosterImportForUpdate :one
SELECT * FROM roster_imports WHERE id = @id AND org_id = @org_id AND class_id = @class_id FOR UPDATE;

-- name: CommitRosterImport :exec
UPDATE roster_imports SET state = 'committed', mapping = @mapping, summary = @summary, committed_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- name: DiscardRosterImport :exec
UPDATE roster_imports SET state = 'discarded'
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- The class's entries, to tell new rows from updates and the absent from the
-- file (UX4-T03s): the state, and the status of the claiming member. One more
-- than the cap, so the caller can refuse a class that exceeds it.
-- name and name_ar are the stored versions (the near match compares each
-- with the same one); shown_name and alt_name are for the absent list.
-- name: ListRosterKeys :many
SELECT e.id, e.institutional_id, e.name, e.name_ar, app_name(e.name, e.name_ar)::text AS shown_name,
       coalesce(app_alt_name(e.name, e.name_ar), '')::text AS alt_name, e.email, e.group_ids, e.claimed_by, e.state, coalesce(m.status, '')::text AS member_status
FROM roster_entries e
LEFT JOIN class_members m ON m.id = e.claimed_by AND m.org_id = e.org_id AND m.class_id = e.class_id
WHERE e.org_id = @org_id AND e.class_id = @class_id
ORDER BY e.id
LIMIT 20001;

-- The class's active members without a claimed entry, with what a row can
-- match them by (the profile's ID reduced, the verified institutional email):
-- as RosterMatches (M1-T09).
-- name: ListUnclaimedMembers :many
SELECT m.id AS member_id,
       coalesce((SELECT app_name(a.display_name, a.display_name_ar) FROM accounts a WHERE a.id = m.account_id AND a.org_id = m.org_id), '')::text AS display_name,
       coalesce((SELECT app_alt_name(a.display_name, a.display_name_ar) FROM accounts a WHERE a.id = m.account_id AND a.org_id = m.org_id), '')::text AS alt_name,
       coalesce(p.institutional_id, '')::text AS profile_id,
       CASE WHEN p.institutional_email_verified_at IS NOT NULL THEN lower(p.institutional_email) ELSE '' END::text AS profile_email
FROM class_members m
LEFT JOIN student_profiles p ON p.account_id = m.account_id AND p.org_id = m.org_id
WHERE m.org_id = @org_id AND m.class_id = @class_id AND m.status = 'active'
  AND NOT EXISTS (SELECT 1 FROM roster_entries c WHERE c.org_id = m.org_id AND c.class_id = m.class_id AND c.claimed_by = m.id)
ORDER BY m.id
LIMIT 20001;

-- The professor's invitations of the last 24 hours (the daily allowance).
-- name: CountRosterInvitesSince :one
SELECT count(*) FROM roster_invites WHERE org_id = @org_id AND sent_by = @sent_by AND created_at > @since;

-- name: AddRosterInvites :exec
INSERT INTO roster_invites (entry_id, org_id, class_id, import_id, sent_by)
SELECT e, @org_id, @class_id, @import_id, @sent_by FROM unnest(@entry_ids::uuid[]) AS e;

-- Serializes one professor's invitations (the allowance is read, then spent).
-- name: LockRosterInviteQuota :exec
-- scope-exempt: an advisory lock keyed on the professor's id, reads no table
SELECT pg_advisory_xact_lock(hashtextextended('roster.invites:' || @sent_by::text, 0));

-- The entries the import leaves out (UX4-T03s remove_absent): removed, never
-- deleted; their claims are released by the member removal.
-- name: RemoveRosterEntries :execrows
UPDATE roster_entries SET state = 'removed', import_id = @import_id, updated_at = now()
WHERE org_id = @org_id AND class_id = @class_id AND state = 'active' AND id = ANY(@ids::uuid[]);

-- name: CreateRosterEntry :exec
INSERT INTO roster_entries (id, org_id, class_id, import_id, institutional_id, name, name_ar, email, group_ids)
VALUES (@id, @org_id, @class_id, @import_id, sqlc.narg(institutional_id), @name, sqlc.narg(name_ar), sqlc.narg(email), @group_ids);

-- An update keeps the ID and email the file leaves empty. The Arabic name
-- is replaced (an empty cell clears it) only when the mapping has an Arabic
-- column (set_name_ar); otherwise the stored one stays (NAMES.md decision 10).
-- name: UpdateRosterEntry :exec
UPDATE roster_entries SET import_id = @import_id, institutional_id = coalesce(sqlc.narg(institutional_id), institutional_id), name = @name,
  name_ar = CASE WHEN @set_name_ar::boolean THEN sqlc.narg(name_ar)::text ELSE name_ar END,
  email = coalesce(sqlc.narg(email), email), group_ids = @group_ids, state = 'active', updated_at = now()
WHERE id = @id AND org_id = @org_id AND class_id = @class_id;

-- A page of the class's active entries by the shown name (app_name: the
-- Arabic one in the Arabic interface when there is one), with the other
-- version (app_alt_name) and their groups; keyset on (lower(shown), id).
-- name: ListRosterEntries :many
SELECT e.id, e.institutional_id, app_name(e.name, e.name_ar)::text AS name, coalesce(app_alt_name(e.name, e.name_ar), '')::text AS alt_name,
       e.email, e.claimed_by, lower(app_name(e.name, e.name_ar))::text AS sort_name,
       coalesce((SELECT jsonb_agg(jsonb_build_object('id', g.id, 'kind', g.kind, 'name', g.name) ORDER BY g.kind, g.name)
                 FROM class_groups g WHERE g.org_id = e.org_id AND g.class_id = e.class_id AND g.id = ANY(e.group_ids)), '[]')::jsonb AS groups
FROM roster_entries e
WHERE e.org_id = @org_id AND e.class_id = @class_id AND e.state = 'active'
  AND (sqlc.narg(after_id)::uuid IS NULL OR (lower(app_name(e.name, e.name_ar)), e.id) > (sqlc.narg(after_name)::text, sqlc.narg(after_id)::uuid))
ORDER BY lower(app_name(e.name, e.name_ar)), e.id
LIMIT @lim;

-- name: CountRosterEntries :one
SELECT count(*) FILTER (WHERE state = 'active') AS entries,
       count(*) FILTER (WHERE state = 'active' AND claimed_by IS NOT NULL) AS claimed
FROM roster_entries WHERE org_id = @org_id AND class_id = @class_id;
