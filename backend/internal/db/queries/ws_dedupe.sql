-- A message claims its id before running; no row back means it is a
-- duplicate (the caller reads the stored ack).
-- name: ClaimWSDedupe :execrows
-- scope-exempt: platform table keyed by the connection's own account
INSERT INTO ws_dedupe (account_id, msg_id) VALUES (@account_id, @msg_id)
ON CONFLICT DO NOTHING;

-- NULL while the first copy still runs.
-- name: GetWSDedupe :one
-- scope-exempt: platform table keyed by the connection's own account
SELECT result FROM ws_dedupe WHERE account_id = @account_id AND msg_id = @msg_id;

-- name: SetWSDedupeResult :exec
-- scope-exempt: platform table keyed by the connection's own account
UPDATE ws_dedupe SET result = @result WHERE account_id = @account_id AND msg_id = @msg_id;

-- A non-final outcome (timeout, internal error) frees the id for a retry.
-- name: ReleaseWSDedupe :exec
-- scope-exempt: platform table keyed by the connection's own account
DELETE FROM ws_dedupe WHERE account_id = @account_id AND msg_id = @msg_id AND result IS NULL;

-- name: PruneWSDedupe :execrows
-- scope-exempt: TTL sweep over a platform table
DELETE FROM ws_dedupe WHERE created_at < @before;
