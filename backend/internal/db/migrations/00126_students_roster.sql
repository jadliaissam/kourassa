-- The students list's roster read (UX4-T01s, docs/specs/class-members.md
-- "The students list"). Two reads had no index led by class_id and, as the
-- application role under RLS on a platform-sized table, scanned the whole table
-- whatever the class (EXPLAIN, spec "Indexes and plans"):
--  * roster_entries: the class's official-list entries (how many, which are
--    claimed); the unique indexes are partial, on the identifier or the email.
--  * attendance_records: each student's attended and counted records over a
--    class's closed sessions. The table's key leads with the session, so the
--    planner read every record (137 700 rows to find 8 100).
--    (class_id, session_id) INCLUDE (org_id, member_id, status) serves it as an
--    index-only read of the class's records: org_id is there because the RLS
--    policy and the join compare it, so the heap is not visited for a page
--    the visibility map marks all-visible. The at-risk rules' and the
--    overview's attendance reads gain from it too.
-- The indexes are plain CREATE INDEX IF NOT EXISTS (the migration runs in a
-- transaction): on a large live table, create them first by hand with CREATE
-- INDEX CONCURRENTLY IF NOT EXISTS (same names and definitions) and the
-- migration then does nothing.
-- Additive; no stored data changes, so no purge, merge, deletion or export
-- change. Down drops the indexes.

-- +goose Up
CREATE INDEX IF NOT EXISTS roster_entries_class_idx ON roster_entries (class_id);
CREATE INDEX IF NOT EXISTS attendance_records_class_idx ON attendance_records (class_id, session_id) INCLUDE (org_id, member_id, status);

-- +goose Down
DROP INDEX IF EXISTS attendance_records_class_idx;
DROP INDEX IF EXISTS roster_entries_class_idx;
