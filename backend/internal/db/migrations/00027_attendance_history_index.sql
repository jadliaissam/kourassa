-- The Attendance tab's history (M1-T18): past sessions and the grid's
-- columns are read newest first by class.

-- +goose Up
CREATE INDEX attendance_sessions_history_idx ON attendance_sessions (class_id, opened_at DESC, id DESC) WHERE status <> 'planned';

-- +goose Down
DROP INDEX attendance_sessions_history_idx;
