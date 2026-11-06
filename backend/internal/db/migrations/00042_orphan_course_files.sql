-- Cleaning up course files nothing uses (owner, Round 102: "images uploaded
-- into a page or syllabus that is never saved should be cleaned up"). The
-- sweeper finds, across professors, after a grace period for drafts:
--   - orphans: a course's file link that no item and no saved page or
--     syllabus text of that course uses (an image uploaded into an editor
--     and never saved);
--   - unconfirmed uploads: a course file signed but never confirmed, so
--     linked to no course.
-- Then, in the owner's scope, the usual release deletes the row and queues
-- the bucket object's deletion (files.delete_object). IDs only.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_orphan_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (course_id uuid, owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT cf.course_id, cf.owner_id, cf.file_id FROM course_files cf
  WHERE cf.created_at < p_before
    AND NOT EXISTS (
      SELECT 1 FROM course_items i
      WHERE i.course_id = cf.course_id
        AND (i.file_id = cf.file_id OR (i.kind = 'page' AND position('/app/files/' || cf.file_id::text IN i.body_md) > 0)))
    AND NOT EXISTS (
      SELECT 1 FROM courses c WHERE c.id = cf.course_id AND position('/app/files/' || cf.file_id::text IN c.syllabus_md) > 0)
  ORDER BY cf.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_orphan_course_files(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_orphan_course_files(timestamptz, integer) TO kourassa_app;

-- +goose StatementBegin
CREATE FUNCTION app_unconfirmed_course_files(p_before timestamptz, p_limit integer)
RETURNS TABLE (owner_id uuid, file_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.owner_id, f.id FROM files f
  WHERE f.org_id IS NULL AND f.purpose = 'course_file' AND f.created_at < p_before
    AND NOT EXISTS (SELECT 1 FROM course_files cf WHERE cf.file_id = f.id)
  ORDER BY f.created_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_unconfirmed_course_files(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_unconfirmed_course_files(timestamptz, integer) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_unconfirmed_course_files(timestamptz, integer);
DROP FUNCTION app_orphan_course_files(timestamptz, integer);
