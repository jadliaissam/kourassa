-- Class release settings (M2-T06): each class decides when each section or
-- chapter of its course appears to its students. No row = hidden (the
-- default); 'visible' = now; 'scheduled' = from opens_at. A chapter appears
-- only while its section does too. released_at records when content.released
-- went out on the class topic (at once, or by the sweeper at opens_at).
-- Org-scoped (the class's org, org RLS); the section is the professor's
-- (owner RLS): the API checks it belongs to the class's course.

-- +goose Up
CREATE TABLE class_section_release (
  class_id    uuid NOT NULL,
  org_id      uuid NOT NULL,
  section_id  uuid NOT NULL REFERENCES course_sections (id) ON DELETE CASCADE,
  mode        text NOT NULL CHECK (mode IN ('visible', 'scheduled')),
  opens_at    timestamptz,
  released_at timestamptz,
  updated_by  uuid NOT NULL REFERENCES accounts (id),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (class_id, section_id),
  CHECK ((mode = 'scheduled') = (opens_at IS NOT NULL)),
  FOREIGN KEY (class_id, org_id) REFERENCES classes (id, org_id) ON DELETE CASCADE
);
CREATE INDEX class_section_release_due_idx ON class_section_release (opens_at) WHERE mode = 'scheduled' AND released_at IS NULL;
CREATE INDEX class_section_release_section_idx ON class_section_release (section_id);
SELECT app_enable_org_rls('class_section_release');
GRANT SELECT, INSERT, DELETE ON class_section_release TO kourassa_app;
GRANT UPDATE (mode, opens_at, released_at, updated_by, updated_at) ON class_section_release TO kourassa_app;

-- Whether a section (or chapter) of the class's course is visible to the
-- class's students at p_now: released (visible, or its date passed) and, for
-- a chapter, its section too. The one rule every student read goes through.
-- +goose StatementBegin
CREATE FUNCTION app_section_visible(p_class uuid, p_org uuid, p_section uuid, p_now timestamptz)
RETURNS boolean
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT EXISTS (
    SELECT 1 FROM course_sections s
    JOIN classes c ON c.id = p_class AND c.org_id = p_org AND c.course_id = s.course_id
    JOIN class_section_release r ON r.class_id = c.id AND r.org_id = c.org_id AND r.section_id = s.id
                                AND (r.mode = 'visible' OR r.opens_at <= p_now)
    WHERE s.id = p_section
      AND (s.parent_id IS NULL OR EXISTS (
        SELECT 1 FROM class_section_release rp
        WHERE rp.class_id = c.id AND rp.org_id = c.org_id AND rp.section_id = s.parent_id
          AND (rp.mode = 'visible' OR rp.opens_at <= p_now))))
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz) TO kourassa_app;

-- A course file reaches a student only through released content (M2-T06
-- narrows M2-T04): a member of a class of the course, and the file is the
-- class's course syllabus' image, or a released item's file, or an image of
-- a released page.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
RETURNS TABLE (object_key text, name text, mime text, uploaded_at timestamptz)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT f.object_key, f.name, f.mime, f.uploaded_at
  FROM files f
  WHERE f.id = p_file AND f.owner_kind = 'professor' AND f.purpose = 'course_file'
    AND EXISTS (
      SELECT 1 FROM course_files cf
      JOIN classes c ON c.course_id = cf.course_id AND c.org_id = p_org
      JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id
      JOIN courses co ON co.id = c.course_id
      WHERE cf.file_id = f.id AND m.account_id = p_account AND m.status = 'active'
        AND (position('/app/files/' || f.id::text IN co.syllabus_md) > 0
          OR EXISTS (
            SELECT 1 FROM course_items i
            WHERE i.course_id = c.course_id
              AND (i.file_id = f.id OR (i.kind = 'page' AND position('/app/files/' || f.id::text IN i.body_md) > 0))
              AND app_section_visible(c.id, c.org_id, i.section_id, now()))))
$$;
-- +goose StatementEnd

-- The classes that released a section (or one of its chapters), across the
-- owner's orgs: the delete confirmation lists them (M2-T02's deferred part).
-- +goose StatementBegin
CREATE FUNCTION app_section_release_classes(p_section uuid, p_owner uuid)
RETURNS TABLE (class_id uuid, class_title text, org_name text)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT DISTINCT c.id, c.title, o.name
  FROM course_sections s
  JOIN class_section_release r ON r.section_id = s.id
  JOIN classes c ON c.id = r.class_id AND c.org_id = r.org_id AND c.owner_id = p_owner
  JOIN orgs o ON o.id = c.org_id
  WHERE s.owner_id = p_owner AND (s.id = p_section OR s.parent_id = p_section)
  ORDER BY o.name, c.title
  LIMIT 100
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_section_release_classes(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_section_release_classes(uuid, uuid) TO kourassa_app;

-- The sweeper's batch: scheduled releases whose date passed and whose
-- content.released has not gone out, across orgs (ids only).
-- +goose StatementBegin
CREATE FUNCTION app_due_releases(p_now timestamptz, p_limit integer)
RETURNS TABLE (class_id uuid, org_id uuid, section_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT r.class_id, r.org_id, r.section_id FROM class_section_release r
  WHERE r.mode = 'scheduled' AND r.released_at IS NULL AND r.opens_at <= least(p_now, now() + interval '1 minute')
  ORDER BY r.opens_at
  LIMIT least(greatest(p_limit, 0), 1000)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_due_releases(timestamptz, integer) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_due_releases(timestamptz, integer) TO kourassa_app;

-- The definers read these as the table owner (FORCE RLS); like
-- check_in_lookup (00019), the policies keep them working if the owner is
-- ever a plain role. course_sections and course_items too (owner RLS).
CREATE POLICY release_lookup ON class_section_release FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY release_lookup ON course_sections FOR SELECT TO CURRENT_USER USING (true);
CREATE POLICY release_lookup ON course_items FOR SELECT TO CURRENT_USER USING (true);

-- +goose Down
DROP POLICY release_lookup ON course_items;
DROP POLICY release_lookup ON course_sections;
DROP POLICY release_lookup ON class_section_release;
DROP FUNCTION app_due_releases(timestamptz, integer);
DROP FUNCTION app_section_release_classes(uuid, uuid);
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app_course_file_for_student(p_file uuid, p_account uuid, p_org uuid)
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
DROP FUNCTION app_section_visible(uuid, uuid, uuid, timestamptz);
DROP TABLE class_section_release;
