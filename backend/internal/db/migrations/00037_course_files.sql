-- Course files (M2-T04): professor-owned files (owner_kind 'professor', no
-- org) used by a course, as a file item or an image in a page. course_files
-- links a file to each course that uses it; files.ref_count counts those
-- links, so a section copied to another course (M2-T09) shares the object.
-- A student reads a course file through app_course_file_for_student, which
-- checks an active membership in a class of the course (courses and their
-- files are owner-RLS). From M2-T06 the release settings narrow it.

-- +goose Up
CREATE TABLE course_files (
  course_id  uuid NOT NULL,
  owner_id   uuid NOT NULL,
  file_id    uuid NOT NULL REFERENCES files (id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (course_id, file_id),
  FOREIGN KEY (course_id, owner_id) REFERENCES courses (id, owner_id)
);
CREATE INDEX course_files_file_idx ON course_files (file_id);
SELECT app_enable_owner_rls('course_files');
GRANT SELECT, INSERT ON course_files TO kourassa_app;

-- File items: kind 'file' points to one of the course's files.
ALTER TABLE course_items DROP CONSTRAINT course_items_kind_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_kind_check CHECK (kind IN ('page', 'link', 'file'));
ALTER TABLE course_items ADD COLUMN file_id uuid;
ALTER TABLE course_items ADD CONSTRAINT course_items_file_check CHECK ((kind = 'file') = (file_id IS NOT NULL));
ALTER TABLE course_items ADD CONSTRAINT course_items_file_fkey FOREIGN KEY (course_id, file_id) REFERENCES course_files (course_id, file_id);

-- A course file as a student may download it: the file of a course that
-- has a class where the account is an active member in the org (no row
-- otherwise). The caller presigns the download from the row.
-- +goose StatementBegin
CREATE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_course_file_for_student(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_course_file_for_student(uuid, uuid, uuid) TO kourassa_app;

-- The definer reads files, course_files and class_members as the table owner
-- (FORCE RLS); like check_in_lookup (00019, which covers classes), these keep
-- it working if the owner is ever a plain role, on their own (not through
-- another task's policies).
CREATE POLICY course_file_lookup ON course_files FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY course_file_lookup ON files FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY course_file_lookup ON class_members FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY course_file_lookup ON class_members;
DROP POLICY course_file_lookup ON files;
DROP POLICY course_file_lookup ON course_files;
DROP FUNCTION app_course_file_for_student(uuid, uuid, uuid);
ALTER TABLE course_items DROP CONSTRAINT course_items_file_fkey;
ALTER TABLE course_items DROP CONSTRAINT course_items_file_check;
ALTER TABLE course_items DROP COLUMN file_id;
ALTER TABLE course_items DROP CONSTRAINT course_items_kind_check;
ALTER TABLE course_items ADD CONSTRAINT course_items_kind_check CHECK (kind IN ('page', 'link'));
DROP TABLE course_files;
