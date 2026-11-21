-- name: NextTopicSeq :one
-- scope-exempt: platform table; the topic is chosen by the emitting service
INSERT INTO topic_seq (topic, last_seq) VALUES (@topic, 1)
ON CONFLICT (topic) DO UPDATE SET last_seq = topic_seq.last_seq + 1
RETURNING last_seq;

-- name: InsertEvent :exec
-- scope-exempt: platform table; the topic is chosen by the emitting service
INSERT INTO events (id, topic, seq, type, payload) VALUES (@id, @topic, @seq, @type, @payload);

-- One event of the same type and payload on each of the topics, in one
-- statement (realtime.EmitEach). The topic_seq rows are taken in topic
-- order, as Emit's rule for several topics asks; ids pairs each topic with
-- its event id.
-- name: InsertEventEach :many
-- scope-exempt: platform table; the topics are chosen by the emitting service
WITH s AS (
  INSERT INTO topic_seq (topic, last_seq)
  SELECT t.topic, 1 FROM unnest(@topics::text[]) AS t (topic) ORDER BY t.topic
  ON CONFLICT (topic) DO UPDATE SET last_seq = topic_seq.last_seq + 1
  RETURNING topic_seq.topic, topic_seq.last_seq
)
INSERT INTO events (id, topic, seq, type, payload)
SELECT p.id, s.topic, s.last_seq, @type::text, @payload::jsonb
FROM s JOIN (
  SELECT (@topics::text[])[i] AS topic, (@ids::uuid[])[i] AS id FROM generate_subscripts(@topics::text[], 1) AS g (i)
) AS p ON p.topic = s.topic
RETURNING events.topic, events.seq;

-- Adds topics to the transaction's app.event_topics, each once: the payload
-- of its one NOTIFY (migration 00011).
-- name: AddEventTopics :exec
-- scope-exempt: a transaction-local setting, no table
SELECT set_config('app.event_topics', array_to_string(ARRAY(
  SELECT DISTINCT x FROM unnest(string_to_array(coalesce(current_setting('app.event_topics', true), ''), ',') || @topics::text[]) AS x
  WHERE x <> '' ORDER BY x), ','), true);

-- name: EventsAfter :many
-- scope-exempt: platform table read by the hub for topics it subscribed itself
SELECT id, seq, type, payload, created_at FROM events
WHERE topic = @topic AND seq > @after
ORDER BY seq
LIMIT @lim;

-- The current seq of each topic (absent: no event yet, seq 0).
-- name: TopicLastSeqs :many
-- scope-exempt: platform table read by the hub for topics it subscribed itself
SELECT topic, last_seq FROM topic_seq WHERE topic = ANY(@topics::text[]);

-- The oldest seq still stored (0 when none): a resume older than it is beyond
-- the replay window.
-- name: TopicFirstSeq :one
-- scope-exempt: platform table read by the hub for topics it subscribed itself
SELECT coalesce(min(seq), 0)::bigint FROM events WHERE topic = @topic;

-- name: PruneEvents :execrows
-- scope-exempt: TTL sweep over a platform table
DELETE FROM events WHERE created_at < @before;

-- Takes the topic_seq rows of topics (made at 0 when absent) in topic order
-- and holds them until the commit (realtime.LockTopics): a transaction that
-- emits to many topics one at a time takes them first, in order, so it cannot
-- deadlock with another that does the same or uses EmitEach.
-- name: LockTopicSeqs :exec
-- scope-exempt: platform table; the topics are chosen by the emitting service
INSERT INTO topic_seq (topic, last_seq)
SELECT t.topic, 0 FROM unnest(@topics::text[]) AS t (topic) ORDER BY t.topic
ON CONFLICT (topic) DO UPDATE SET last_seq = topic_seq.last_seq;
