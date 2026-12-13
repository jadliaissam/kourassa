-- An item moves to another section or chapter of its course (MCP-T09:
-- item_move). The composite foreign key (section_id, course_id) keeps it in
-- its course; owner RLS is unchanged.

-- +goose Up
GRANT UPDATE (section_id) ON course_items TO kourassa_app;

-- +goose Down
REVOKE UPDATE (section_id) ON course_items FROM kourassa_app;
