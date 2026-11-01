-- A per-browser device id with each check-in (M1-T17 flags): the web app
-- keeps a random id in localStorage and sends it; only its SHA-256 is
-- stored. Advisory: it groups students who checked in from one browser,
-- which an IP and user agent cannot do on a shared campus network. Never
-- required, never a reason to refuse. Spec: docs/specs/attendance.md.

-- +goose Up
ALTER TABLE attendance_records ADD COLUMN check_in_device bytea;

-- +goose Down
ALTER TABLE attendance_records DROP COLUMN check_in_device;
