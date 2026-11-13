-- Unreferenced org files (M3-T19e). An org file nothing points to any more
-- is deleted after a grace (24 h, the caller's p_before): a replaced logo or
-- profile photo, a roster, a justification's file or a feedback screenshot
-- uploaded but never used. The sweeper task files.clean_unreferenced lists
-- them through app_unreferenced_org_files (ids and orgs only), then deletes
-- each in its org's scope through app_delete_unreferenced_file, which checks
-- again under the file's row lock and returns its object key; the caller
-- queues files.delete_object in the same transaction. Professors' course
-- files have their own cleanup (00042). Spec: docs/specs/files.md
-- (Unreferenced org files). Additive: indexes and functions.

-- +goose Up
-- The references the look-up checks (absence_justifications and
-- course_files have theirs).
CREATE INDEX roster_imports_file_idx ON roster_imports (file_id);
CREATE INDEX feedback_file_idx ON feedback (file_id) WHERE file_id IS NOT NULL;
CREATE INDEX accounts_photo_file_idx ON accounts (photo_file_id) WHERE photo_file_id IS NOT NULL;
CREATE INDEX orgs_logo_file_idx ON orgs (logo_file_id) WHERE logo_file_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION app_unreferenced_org_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (id uuid, org_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.id, f.org_id FROM files f
  WHERE f.org_id IS NOT NULL AND f.created_at < least(p_before, now())
    AND NOT EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = f.id)
    AND NOT EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_unreferenced_org_files(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_unreferenced_org_files(timestamptz, integer) TO kourassa_app;

-- Deletes the file when it is still an unreferenced org file of p_org older
-- than p_before (under its row lock: a consumer taking it meanwhile either
-- committed first, and it is kept, or waits and then fails on the missing
-- row). Returns its object key, or NULL when kept.
-- +goose StatementBegin
CREATE FUNCTION app_delete_unreferenced_file(p_file uuid, p_org uuid, p_before timestamptz)
RETURNS text
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
DECLARE
  v_key text;
BEGIN
  SELECT f.object_key INTO v_key FROM files f
  WHERE f.id = p_file AND f.org_id = p_org AND f.created_at < least(p_before, now())
  FOR UPDATE;
  IF NOT FOUND
    OR EXISTS (SELECT 1 FROM orgs x WHERE x.logo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM accounts x WHERE x.photo_file_id = p_file)
    OR EXISTS (SELECT 1 FROM roster_imports x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM absence_justifications x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM feedback x WHERE x.file_id = p_file)
    OR EXISTS (SELECT 1 FROM course_files x WHERE x.file_id = p_file) THEN
    RETURN NULL;
  END IF;
  DELETE FROM files WHERE id = p_file;
  RETURN v_key;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_delete_unreferenced_file(uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_delete_unreferenced_file(uuid, uuid, timestamptz) TO kourassa_app;

-- The definers work as the table owner (FORCE RLS on these tables); the
-- existing purge_student and purge_class policies already cover files,
-- accounts (SELECT), roster_imports, absence_justifications, feedback and
-- course_files (SELECT). orgs has no RLS.

-- +goose Down
DROP FUNCTION app_delete_unreferenced_file(uuid, uuid, timestamptz);
DROP FUNCTION app_unreferenced_org_files(timestamptz, integer);
DROP INDEX orgs_logo_file_idx;
DROP INDEX accounts_photo_file_idx;
DROP INDEX feedback_file_idx;
DROP INDEX roster_imports_file_idx;
