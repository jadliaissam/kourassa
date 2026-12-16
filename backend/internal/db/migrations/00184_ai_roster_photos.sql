-- A class list read from a photo (RP-T01; docs/specs/ai.md "Class list from
-- a photo", roster.md "From a photo"). The professor uploads a photo of a
-- printed class list (files purpose roster_photo); the provider reads the
-- students' rows from it with the professor's key (or the org's key where
-- the admin turned it on for the class). The server writes nothing to the
-- roster: the web shows the rows to check and edit, then imports them as a
-- CSV through the roster's own inline import.
--
-- ai_roster_photos: one row per request, owner RLS. It holds the photo's
-- file id (the photo itself is unreferenced, so the files cleanup deletes
-- it after 24 hours) and the rows read (students) for the GET of the
-- request; kept 1 hour (expires_at), purged hourly by
-- app_purge_ai_roster_photos. Goes with the request, the class and the
-- account (cascade).
--
-- ai_requests.kind gains 'roster'.
-- Additive: a new table, a widened CHECK and a function; older binaries
-- never read them.

-- +goose Up
-- NOT VALID then VALIDATE: the validation takes a lighter lock than a plain ADD.
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest', 'section', 'page', 'roster')) NOT VALID;
ALTER TABLE ai_requests VALIDATE CONSTRAINT ai_requests_kind_check;

CREATE TABLE ai_roster_photos (
  request_id uuid PRIMARY KEY REFERENCES ai_requests (id) ON DELETE CASCADE,
  owner_id   uuid NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
  class_id   uuid NOT NULL REFERENCES classes (id) ON DELETE CASCADE,
  -- The photo (no foreign key: the files cleanup removes it on its own).
  file_id    uuid NOT NULL,
  -- The rows read, set when the request is done.
  students   jsonb CHECK (students IS NULL OR jsonb_typeof(students) = 'array'),
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '1 hour'
);
-- The cascades from the account and the class; the purge.
CREATE INDEX ai_roster_photos_owner_idx ON ai_roster_photos (owner_id);
CREATE INDEX ai_roster_photos_class_idx ON ai_roster_photos (class_id);
CREATE INDEX ai_roster_photos_expires_idx ON ai_roster_photos (expires_at);
SELECT app_enable_owner_rls('ai_roster_photos');
GRANT SELECT, INSERT ON ai_roster_photos TO kourassa_app;
GRANT UPDATE (students) ON ai_roster_photos TO kourassa_app;
-- The purge below runs as the table's owner, across professors.
CREATE POLICY ai_purge ON ai_roster_photos TO CURRENT_USER USING (true) WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION app_purge_ai_roster_photos(p_now timestamptz) RETURNS integer
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  -- p_now is the caller's clock (tests move it), never more than a minute ahead of the database's.
  t timestamptz := least(p_now, now() + interval '1 minute');
  n integer;
BEGIN
  -- Bounded per run (the sweeper runs hourly).
  DELETE FROM ai_roster_photos WHERE request_id IN (SELECT request_id FROM ai_roster_photos WHERE expires_at <= t LIMIT 10000);
  GET DIAGNOSTICS n = ROW_COUNT;
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_purge_ai_roster_photos(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_purge_ai_roster_photos(timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_purge_ai_roster_photos(timestamptz);
DROP TABLE ai_roster_photos;
-- Rows the old CHECK refuses are rewritten first: a roster request keeps
-- counting in the usage as a page generation (an older binary finds no page
-- row for it and fails it ai_target_gone if it is still open).
UPDATE ai_requests SET kind = 'page' WHERE kind = 'roster';
ALTER TABLE ai_requests DROP CONSTRAINT ai_requests_kind_check;
ALTER TABLE ai_requests ADD CONSTRAINT ai_requests_kind_check CHECK (kind IN ('key_test', 'generate', 'suggest', 'section', 'page'));
