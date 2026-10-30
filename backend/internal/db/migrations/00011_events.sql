-- Stored events for user:{id} and class:{id} topics (ROADMAP 2.5, M0-T18).
-- Design: docs/specs/realtime.md.
--
-- Platform tables, no RLS: payloads hold IDs and kinds only (never grades or
-- personal text), rows are written by the service transaction that makes
-- the change and read only by the WebSocket hub, which decides the topics.
--
-- topic_seq allocates the per-topic seq under its row lock, so the commits
-- of one topic happen in seq order and a reader never sees a gap. Each
-- emitting transaction adds its topics to the local setting
-- app.event_topics; the deferred trigger notifies with that same list for
-- every row at commit, and Postgres folds identical notifications of a
-- transaction into one: one NOTIFY per transaction. Over 7900 bytes the
-- payload is '*' (catch up every subscribed topic).

-- +goose Up
CREATE TABLE topic_seq (
  topic    text PRIMARY KEY,
  last_seq bigint NOT NULL
);

CREATE TABLE events (
  id         uuid PRIMARY KEY,
  topic      text NOT NULL,
  seq        bigint NOT NULL,
  type       text NOT NULL,
  payload    jsonb NOT NULL DEFAULT '{}',
  -- clock_timestamp(): taken after the topic_seq lock, so per topic it grows
  -- with seq and the prune leaves a contiguous tail.
  created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  UNIQUE (topic, seq)
);
CREATE INDEX events_created ON events (created_at);

-- +goose StatementBegin
CREATE FUNCTION events_notify() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  topics text := coalesce(current_setting('app.event_topics', true), '');
BEGIN
  IF topics = '' OR length(topics) > 7900 THEN
    topics := '*';
  END IF;
  PERFORM pg_notify('events', topics);
  RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER events_notify AFTER INSERT ON events
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION events_notify();

GRANT SELECT, INSERT, UPDATE ON topic_seq TO kourassa_app;
GRANT SELECT, INSERT, DELETE ON events TO kourassa_app;

-- +goose Down
DROP TABLE events;
DROP FUNCTION events_notify();
DROP TABLE topic_seq;
