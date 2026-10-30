-- WebSocket message dedupe (ROADMAP M0-T17). Design: docs/specs/realtime.md.
--
-- Platform table, no RLS, like sessions: rows hold an account id, the
-- client's message id and the ack already sent for it (IDs and codes only).
-- A retried message gets the same ack without running again. The sweeper
-- deletes rows past the TTL (ws.dedupe_prune).

-- +goose Up
CREATE TABLE ws_dedupe (
  account_id uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  msg_id     text NOT NULL,
  result     jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id, msg_id)
);
CREATE INDEX ws_dedupe_created ON ws_dedupe (created_at);

GRANT SELECT, INSERT, DELETE ON ws_dedupe TO kourassa_app;

-- +goose Down
DROP TABLE ws_dedupe;
