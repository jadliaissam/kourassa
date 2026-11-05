-- The contact form's daily cap (owner, Round 102): emails sent per day
-- (Africa/Casablanca), at most CONTACT_MAX_PER_DAY. Not tenant data: no
-- org, no RLS. One row per day; old rows are a few bytes and kept.

-- +goose Up
CREATE TABLE contact_daily (
  day    date PRIMARY KEY,
  emails integer NOT NULL CHECK (emails >= 0)
);
GRANT SELECT, INSERT, UPDATE ON contact_daily TO kourassa_app;

-- +goose Down
DROP TABLE contact_daily;
