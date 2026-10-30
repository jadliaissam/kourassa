-- WebSocket message dedupe (ROADMAP M0-T17). Design: docs/specs/realtime.md.
--
-- Platform table, no RLS, like sessions: rows hold an account id, the
-- client's message id and the ack sent for it. A message claims its row
-- (result NULL) before it runs, so a retry, even a concurrent one on another
-- connection, never runs it again: it gets the stored ack, or "in_progress"
-- while the first copy runs. `json`, not `jsonb`: the ack replays byte for
-- byte. The sweeper deletes rows past the TTL (ws.dedupe_prune).

-- +goose Up
CREATE TABLE ws_dedupe (
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  msg_id     text NOT NULL,
  result     json,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, msg_id)
);
CREATE INDEX ws_dedupe_created ON ws_dedupe (created_at);

GRANT SELECT, INSERT, UPDATE, DELETE ON ws_dedupe TO kourassa_app;

-- +goose Down
DROP TABLE ws_dedupe;
