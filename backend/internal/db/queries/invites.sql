-- Professor invites of the scoped org (RLS: org_isolation). Every query also
-- names org_id itself (scope lint). The token lookup without a scope is the
-- SECURITY DEFINER function app_invite_by_token (migration 00007).

-- name: CreateInvite :one
INSERT INTO invites (id, org_id, email, locale, token_hash, expires_at, invited_by, replaces)
VALUES (@id, @org_id, @email, @locale, @token_hash, @expires_at, @invited_by, sqlc.narg(replaces))
RETURNING *;

-- Newest first; open_only keeps those neither accepted nor revoked (expired
-- ones included: the admin resends or revokes them).
-- name: ListInvites :many
SELECT * FROM invites
WHERE org_id = @org_id
  AND (NOT @open_only::boolean OR (accepted_at IS NULL AND revoked_at IS NULL))
ORDER BY created_at DESC, id
LIMIT 200;

-- name: GetInviteForUpdate :one
SELECT * FROM invites WHERE id = @id AND org_id = @org_id FOR UPDATE;

-- name: GetOpenInviteByEmail :one
SELECT * FROM invites
WHERE org_id = @org_id AND lower(email) = lower(@email) AND accepted_at IS NULL AND revoked_at IS NULL
FOR UPDATE;

-- name: RevokeInvite :one
UPDATE invites SET revoked_at = now()
WHERE id = @id AND org_id = @org_id AND accepted_at IS NULL AND revoked_at IS NULL
RETURNING *;

-- name: MarkInviteAccepted :one
UPDATE invites SET accepted_at = now()
WHERE id = @id AND org_id = @org_id AND accepted_at IS NULL AND revoked_at IS NULL
RETURNING *;
