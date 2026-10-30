-- name: NextTopicSeq :one
-- scope-exempt: platform table; the topic is chosen by the emitting service
INSERT INTO topic_seq (topic, last_seq) VALUES (@topic, 1)
ON CONFLICT (topic) DO UPDATE SET last_seq = topic_seq.last_seq + 1
RETURNING last_seq;

-- name: InsertEvent :exec
-- scope-exempt: platform table; the topic is chosen by the emitting service
INSERT INTO events (id, topic, seq, type, payload) VALUES (@id, @topic, @seq, @type, @payload);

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
