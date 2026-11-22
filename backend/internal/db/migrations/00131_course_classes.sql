-- The classes that use a course (UX6-T04): the course page's "Classes liees"
-- tab and its counter. A course is the professor's, a class is an org's, so
-- the owner's classes of one course can sit in several orgs: a definer reads
-- them across the owner's orgs (like app_section_release_classes, 00040).
-- Read only, the owner's classes only (c.owner_id = p_owner: the caller
-- passes the course's owner and the web only asks the owner). No table, no
-- column and no index: classes_course_idx (course_id, 00015) finds the
-- classes and the class_members primary key (class_id, account_id) counts
-- their students (EXPLAIN in docs/specs/courses.md).

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_course_classes(p_course uuid, p_owner uuid)
RETURNS TABLE (class_id uuid, org_id uuid, org_name text, class_title text, semester_label text, students integer, archived_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id, c.org_id, o.name, c.title, s.label,
         (SELECT count(*) FROM class_members m WHERE m.class_id = c.id AND m.org_id = c.org_id AND m.status = 'active')::integer,
         c.archived_at
  FROM classes c
  JOIN orgs o ON o.id = c.org_id
  JOIN semesters s ON s.id = c.semester_id AND s.org_id = c.org_id
  WHERE c.course_id = p_course AND c.owner_id = p_owner
  ORDER BY c.archived_at IS NOT NULL, o.name, c.title, c.id
  LIMIT 200
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_course_classes(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_course_classes(uuid, uuid) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_course_classes(uuid, uuid);
