-- Course edits reach the classes live (M2-T10a): a change to a course's
-- sections, chapters, items or syllabus emits content.updated on the topic
-- of every class that reads the course. A course belongs to its professor,
-- not to an org, and its classes can sit in several of the professor's
-- orgs, out of the request's RLS scope: this definer lists them (IDs only,
-- the owner's classes only, bounded).

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app_course_class_ids(p_course uuid, p_owner uuid)
RETURNS SETOF uuid
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT c.id FROM classes c
  WHERE c.course_id = p_course AND c.owner_id = p_owner
  ORDER BY c.id
  LIMIT 500
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_course_class_ids(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_course_class_ids(uuid, uuid) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_course_class_ids(uuid, uuid);
