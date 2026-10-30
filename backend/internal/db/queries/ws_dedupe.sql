-- name: GetWSDedupe :one
-- scope-exempt: platform table keyed by the connection's own account
SELECT result FROM ws_dedupe WHERE account_id = @account_id AND msg_id = @msg_id;

-- A concurrent duplicate keeps the first ack (the caller re-reads it).
-- name: PutWSDedupe :execrows
-- scope-exempt: platform table keyed by the connection's own account
INSERT INTO ws_dedupe (account_id, msg_id, result) VALUES (@account_id, @msg_id, @result)
ON CONFLICT DO NOTHING;

-- name: PruneWSDedupe :execrows
-- scope-exempt: TTL sweep over a platform table
DELETE FROM ws_dedupe WHERE created_at < @before;
