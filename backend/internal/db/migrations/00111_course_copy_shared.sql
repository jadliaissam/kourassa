-- Copying from a shared course (M10-T04b, decision 10 of docs/plans/M10.md).
-- A professor a course is shared with at role copy or edit copies its
-- sections and its bank's questions into their own courses. The copies are
-- the copier's rows; the files the copies use must be too, so that the copier
-- keeps working files after the owner deletes theirs or ends the share.
--
-- Decision: the copier gets their own files row for each file, pointing at
-- the same object in the bucket (no bytes copied). Each row has its owner,
-- its own ref_count (the copier's courses that use it), its own course_files
-- links, cleanup and quota line; the object is shared. So:
--   * object_key is unique per owner, not globally: (object_key, owner_id).
--     A professor holds at most one row per object, which a second copy
--     reuses.
--   * the files.delete_object job deletes an object only when no files row
--     names its key any more (app_file_object_in_use), under a transaction
--     advisory lock on the key, which a copy also takes before it reads the
--     source rows and adds the copier's: either the copy sees the source row
--     gone (409 file_gone), or the job sees the copier's row and keeps the
--     object.
--   * app_rewrite_file_refs points the copied pages' and prompts' images
--     (/app/files/{id}) at the copier's rows.
-- Spec: docs/specs/files.md ("Files of a copy from a shared course"),
-- docs/specs/courses.md, docs/specs/questions.md.

-- +goose Up
ALTER TABLE files DROP CONSTRAINT files_object_key_key;
ALTER TABLE files ADD CONSTRAINT files_object_key_owner_key UNIQUE (object_key, owner_id);

-- Whether any files row still names the object p_key (any owner, any org):
-- the delete job's last check. Yes or no only; keys are random.
-- +goose StatementBegin
CREATE FUNCTION app_file_object_in_use(p_key text)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (SELECT 1 FROM files WHERE object_key = p_key)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_file_object_in_use(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_file_object_in_use(text) TO kourassa_app;

-- p_body with each /app/files/{p_src[i]} replaced by /app/files/{p_dst[i]}.
-- The ids are UUIDs (fixed length, no prefix of one another), so the
-- replacements cannot overlap.
-- +goose StatementBegin
CREATE FUNCTION app_rewrite_file_refs(p_body text, p_src uuid[], p_dst uuid[])
RETURNS text
LANGUAGE plpgsql IMMUTABLE SET search_path = pg_catalog, pg_temp AS $$
DECLARE
  out text := p_body;
BEGIN
  IF out IS NULL OR position('/app/files/' IN out) = 0 THEN
    RETURN out;
  END IF;
  FOR i IN 1 .. coalesce(cardinality(p_src), 0) LOOP
    out := replace(out, '/app/files/' || p_src[i]::text, '/app/files/' || p_dst[i]::text);
  END LOOP;
  RETURN out;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_rewrite_file_refs(text, uuid[], uuid[]) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_rewrite_file_refs(text, uuid[], uuid[]) TO kourassa_app;

-- +goose Down
-- Fails while two rows share an object (a copy from a shared course exists):
-- those rows must go first, or the copiers would lose their files. Roll it
-- back with the code: without app_file_object_in_use, the files.delete_object
-- job (internal/files/delete_job.go) fails on every object.
DROP FUNCTION app_rewrite_file_refs(text, uuid[], uuid[]);
DROP FUNCTION app_file_object_in_use(text);
ALTER TABLE files DROP CONSTRAINT files_object_key_owner_key;
ALTER TABLE files ADD CONSTRAINT files_object_key_key UNIQUE (object_key);
