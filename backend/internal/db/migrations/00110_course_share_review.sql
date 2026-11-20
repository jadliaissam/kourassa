-- Course sharing (M10-T04a review): the collaborators' read of course files
-- (00109) asked for every course_files row of the shared courses in a
-- sub-select that any files query (the owner's, a student's, the chat's)
-- would build, with a scan of course_files. The policy now asks a definer
-- per candidate row, after the cheap column tests and only in a professor
-- scope: one probe of course_files_file_idx for the file. A SECURITY DEFINER
-- function is never inlined, so the planner cannot turn it back into a
-- hashed scan. Same rows as before. Spec: docs/specs/db-tenancy.md.
--
-- Also (same review): an edit collaborator may not delete a section, a
-- chapter or an item the owner's classes use, since the delete would cascade
-- into those classes (release rows, after_item prerequisites, the students'
-- progress). app_course_content_in_use tells the API; the owner's own delete
-- is unchanged. Spec: docs/specs/courses.md ("Sharing with named professors").

-- +goose Up
-- Whether the course file p_file is linked to a course shared with the
-- transaction's account (any role, app_shared_courses).
-- +goose StatementBegin
CREATE FUNCTION app_shared_course_file(p_file uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM course_files cf
    WHERE cf.file_id = p_file AND cf.course_id IN (SELECT app_shared_courses(false)))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_shared_course_file(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_shared_course_file(uuid) TO kourassa_app;

-- Whether a class (any of the owner's, in any org) releases the section
-- p_section or one of its chapters, or the section of the item p_item or its
-- parent (any mode: visible, scheduled, after_item), or uses an item of them
-- (or p_item) as an after_item prerequisite. One of p_section, p_item is set.
-- It answers only to the course's owner or an edit collaborator (false
-- otherwise), and says nothing about which classes.
-- +goose StatementBegin
CREATE FUNCTION app_course_content_in_use(p_course uuid, p_section uuid, p_item uuid)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  WITH secs AS (
    SELECT cs.id FROM course_sections cs
    WHERE cs.course_id = p_course AND (cs.id = p_section OR cs.parent_id = p_section)
    UNION
    SELECT x.id FROM course_items i
    JOIN course_sections cs ON cs.id = i.section_id AND cs.course_id = i.course_id
    JOIN course_sections x ON x.course_id = cs.course_id AND (x.id = cs.id OR x.id = cs.parent_id)
    WHERE i.id = p_item AND i.course_id = p_course
  ), items AS (
    SELECT i.id FROM course_items i
    WHERE i.course_id = p_course AND (i.id = p_item OR (p_section IS NOT NULL AND i.section_id IN (
      SELECT cs.id FROM course_sections cs WHERE cs.course_id = p_course AND (cs.id = p_section OR cs.parent_id = p_section))))
  )
  SELECT (EXISTS (SELECT 1 FROM courses c WHERE c.id = p_course AND c.owner_id = app_account_id())
          OR p_course IN (SELECT app_shared_courses(true)))
    AND (EXISTS (SELECT 1 FROM class_section_release r WHERE r.section_id IN (SELECT id FROM secs))
      OR EXISTS (SELECT 1 FROM class_section_release r WHERE r.prerequisite_item_id IN (SELECT id FROM items)))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_course_content_in_use(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_course_content_in_use(uuid, uuid, uuid) TO kourassa_app;

DROP POLICY collaborator_read ON files;
CREATE POLICY collaborator_read ON files FOR SELECT TO kourassa_app
  USING (org_id IS NULL AND purpose = 'course_file' AND app_role() = 'professor'
    AND owner_id <> app_account_id() AND app_shared_course_file(id));

-- +goose Down
DROP POLICY collaborator_read ON files;
CREATE POLICY collaborator_read ON files FOR SELECT TO kourassa_app
  USING (org_id IS NULL AND purpose = 'course_file'
    AND id IN (SELECT cf.file_id FROM course_files cf WHERE cf.course_id IN (SELECT app_shared_courses(false))));
DROP FUNCTION app_shared_course_file(uuid);
DROP FUNCTION app_course_content_in_use(uuid, uuid, uuid);
