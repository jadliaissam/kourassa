-- The student materials reader (M2-T07): an active member of a class reads
-- the released sections and chapters of its course (app_section_visible,
-- M2-T06) and their items, and marks items done. Course content is the
-- professor's (owner RLS): the reads go through SECURITY DEFINER functions
-- that check the membership and the release themselves.

-- +goose Up
CREATE TABLE item_progress (
  member_id uuid NOT NULL,
  item_id   uuid NOT NULL REFERENCES course_items (id) ON DELETE CASCADE,
  class_id  uuid NOT NULL,
  org_id    uuid NOT NULL,
  done_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (member_id, item_id),
  FOREIGN KEY (member_id, class_id, org_id) REFERENCES class_members (id, class_id, org_id) ON DELETE CASCADE
);
CREATE INDEX item_progress_class_idx ON item_progress (class_id, item_id);
SELECT app_enable_org_rls('item_progress');
-- A student's scope reaches only its own memberships' progress.
CREATE POLICY item_progress_own ON item_progress AS RESTRICTIVE TO kourassa_app
  USING (app_role() IS DISTINCT FROM 'student' OR member_id IN (SELECT m.id FROM class_members m WHERE m.account_id = app_account_id()))
  WITH CHECK (app_role() IS DISTINCT FROM 'student' OR member_id IN (SELECT m.id FROM class_members m WHERE m.account_id = app_account_id()));
GRANT SELECT, INSERT, DELETE ON item_progress TO kourassa_app;

-- The visible outline of the class's course for an active member, each
-- visible section or chapter with its items (no page bodies), in order; an
-- empty section has one row with null item columns. No rows otherwise.
-- +goose StatementBegin
CREATE FUNCTION app_student_materials(p_class uuid, p_org uuid, p_account uuid, p_now timestamptz)
RETURNS TABLE (section_id uuid, parent_id uuid, section_title text, section_position integer, depth smallint,
               item_id uuid, kind text, item_title text, url text, file_id uuid, file_name text, file_mime text, file_size bigint, item_position integer)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT s.id, s.parent_id, s.title, s.position, s.depth,
         i.id, i.kind, i.title, i.url, i.file_id, f.name, f.mime, f.size, i.position
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_sections s ON s.course_id = c.course_id
  LEFT JOIN course_items i ON i.section_id = s.id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now)
  ORDER BY s.depth, s.position, s.id, i.position, i.id
  LIMIT 20000
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_materials(uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_student_materials(uuid, uuid, uuid, timestamptz) TO kourassa_app;

-- One item of a visible section for an active member, a page with its body.
-- +goose StatementBegin
CREATE FUNCTION app_student_item(p_class uuid, p_org uuid, p_account uuid, p_item uuid, p_now timestamptz)
RETURNS TABLE (item_id uuid, section_id uuid, section_title text, kind text, title text, body_md text, url text,
               file_id uuid, file_name text, file_mime text, file_size bigint, member_id uuid)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = pg_catalog, public, pg_temp AS $$
  SELECT i.id, s.id, s.title, i.kind, i.title, i.body_md, i.url, i.file_id, f.name, f.mime, f.size, m.id
  FROM classes c
  JOIN class_members m ON m.class_id = c.id AND m.org_id = c.org_id AND m.account_id = p_account AND m.status = 'active'
  JOIN course_items i ON i.course_id = c.course_id AND i.id = p_item
  JOIN course_sections s ON s.id = i.section_id
  LEFT JOIN files f ON f.id = i.file_id AND f.uploaded_at IS NOT NULL
  WHERE c.id = p_class AND c.org_id = p_org AND app_section_visible(c.id, c.org_id, s.id, p_now)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION app_student_item(uuid, uuid, uuid, uuid, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_student_item(uuid, uuid, uuid, uuid, timestamptz) TO kourassa_app;

-- +goose Down
DROP FUNCTION app_student_item(uuid, uuid, uuid, uuid, timestamptz);
DROP FUNCTION app_student_materials(uuid, uuid, uuid, timestamptz);
DROP TABLE item_progress;
