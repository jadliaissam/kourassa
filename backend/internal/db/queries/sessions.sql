-- name: CreateSession :one
INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, ip, user_agent, last_used_at, login_email_id)
VALUES (@id, @account_id, @token_hash, @expires_at, sqlc.narg(active_org_id), sqlc.narg(ip), sqlc.narg(user_agent), @now, sqlc.narg(login_email_id))
RETURNING *;

-- name: GetSessionByTokenHash :one
SELECT * FROM sessions WHERE token_hash = @token_hash AND expires_at > @now;

-- Sliding expiry. Only when last_used_at is older than @touch_before, so a busy
-- client does not write on every request; no row means nothing to refresh.
-- name: TouchSession :one
UPDATE sessions SET expires_at = @expires_at, last_used_at = @now
WHERE id = @id AND last_used_at < @touch_before
RETURNING expires_at;

-- name: DeleteSession :execrows
DELETE FROM sessions WHERE id = @id;

-- Logout by token, regardless of the account's state, so a disabled account's
-- session cannot come back to life when the account is re-enabled.
-- name: DeleteSessionByTokenHash :one
DELETE FROM sessions WHERE token_hash = @token_hash
RETURNING id, account_id, impersonator_id, active_org_id;

-- Housekeeping (sweeper): expired sessions are already unusable (the lookup
-- checks expires_at); this only frees the rows.
-- name: DeleteExpiredSessions :execrows
DELETE FROM sessions WHERE expires_at <= @now;

-- The org switcher: the caller has checked the membership.
-- name: SetSessionActiveOrg :execrows
UPDATE sessions SET active_org_id = @active_org_id WHERE id = @id;

-- The devices list: the account's own live sessions (an admin's
-- impersonation sessions are not the account's devices).
-- name: ListAccountSessions :many
SELECT * FROM sessions
WHERE account_id = @account_id AND impersonator_id IS NULL AND expires_at > @now
ORDER BY last_used_at DESC, id
LIMIT 50;

-- name: DeleteAccountSession :execrows
DELETE FROM sessions WHERE id = @id AND account_id = @account_id AND impersonator_id IS NULL;

-- "Sign out other devices": the account's other sessions, and the
-- impersonation sessions it started (an admin's).
-- name: DeleteOtherAccountSessions :execrows
DELETE FROM sessions
WHERE id <> @keep AND ((account_id = @account_id AND impersonator_id IS NULL) OR impersonator_id = @account_id);

-- After a password reset: every session of the account ends, and every
-- impersonation it started.
-- name: DeleteAllAccountSessions :execrows
DELETE FROM sessions WHERE account_id = @account_id OR impersonator_id = @account_id;

-- Re-authentication (password now, Google later): the account proved its
-- identity again on this session. Not on an impersonation session.
-- name: MarkSessionReauthenticated :execrows
UPDATE sessions SET reauthenticated_at = @at
WHERE id = @id AND impersonator_id IS NULL;

-- Spends a re-authentication newer than @since (one per impersonation start):
-- no row means none is fresh.
-- name: SpendSessionReauth :one
UPDATE sessions SET reauthenticated_at = NULL
WHERE id = @id AND impersonator_id IS NULL AND reauthenticated_at > @since
RETURNING expires_at;

-- name: CreateImpersonationSession :one
INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason,
                      parent_session_id, ip, user_agent, last_used_at)
VALUES (@id, @account_id, @token_hash, @expires_at, @active_org_id, @impersonator_id, @reason,
        @parent_session_id, sqlc.narg(ip), sqlc.narg(user_agent), @now)
RETURNING *;

-- Stop: only an impersonation session. The row says which org and admin
-- (the request's actor may have lost the org scope meanwhile).
-- name: DeleteImpersonationSession :one
DELETE FROM sessions WHERE id = @id AND impersonator_id IS NOT NULL
RETURNING id, account_id, impersonator_id, active_org_id;

-- The impersonation sessions a session end takes with it, deleted first so
-- each can be audited (the parent's ON DELETE CASCADE would end them
-- silently): children of a parent session (by id or token hash), those an
-- admin started, or those acting as an account. NULL criteria match nothing.
-- name: DeleteImpersonationsEnding :many
DELETE FROM sessions s
WHERE s.impersonator_id IS NOT NULL AND (
     s.parent_session_id = sqlc.narg(parent_id)
  OR s.parent_session_id IN (SELECT p.id FROM sessions p WHERE p.token_hash = sqlc.narg(parent_token_hash))
  OR s.impersonator_id = sqlc.narg(impersonator_id)
  OR s.account_id = sqlc.narg(account_id))
RETURNING s.id, s.account_id, s.impersonator_id, s.active_org_id;
