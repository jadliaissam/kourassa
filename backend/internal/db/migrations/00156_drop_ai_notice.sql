-- The students' AI notice was removed in AI-T01s (v2.3), which stopped
-- reading and writing classes.ai_notice_enabled (migration 00099). The column
-- is dropped one release later, so a rollback to v2.3 still works.

-- +goose Up
ALTER TABLE classes DROP COLUMN ai_notice_enabled;

-- +goose Down
ALTER TABLE classes ADD COLUMN ai_notice_enabled boolean NOT NULL DEFAULT true;
GRANT UPDATE (ai_notice_enabled) ON classes TO kourassa_app;
