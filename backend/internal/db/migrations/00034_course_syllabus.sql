-- The course syllabus (M2-T01): Markdown, at most 50,000 characters, shown
-- to the students of every class linked to the course (always visible, not
-- subject to release: ROADMAP issue 17). Courses are owner-RLS: a student
-- reads it through app_class_syllabus, which checks the membership itself.

-- +goose Up
ALTER TABLE courses ADD COLUMN syllabus_md text NOT NULL DEFAULT '' CHECK (length(syllabus_md) <= 50000);
GRANT UPDATE (syllabus_md) ON courses TO kourassa_app;

-- The syllabus of a class's course, for an active member of the class
-- (no row otherwise).
-- +goose StatementBegin
CREATE FUNCTION app_class_syllabus(p_class uuid, p_org uuid, p_account uuid)
RETURNS TABLE (course_title text, syllabus_md text, updated_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT co.title, co.syllabus_md, co.updated_at
  FROM classes c
  JOIN courses co ON co.id = c.course_id
  WHERE c.id = p_class AND c.org_id = p_org
    AND EXISTS (SELECT 1 FROM class_members m
                WHERE m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active')
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_class_syllabus(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_class_syllabus(uuid, uuid, uuid) TO kourassa_app;

-- The definer reads courses as the table owner (owner RLS, forced); like
-- check_in_lookup (00019), this keeps it working if the owner is ever a
-- plain role. classes and class_members have theirs (00019, 00031).
CREATE POLICY syllabus_lookup ON courses FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY syllabus_lookup ON courses;
DROP FUNCTION app_class_syllabus(uuid, uuid, uuid);
ALTER TABLE courses DROP COLUMN syllabus_md;
